package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"

	"golang.org/x/mod/semver"
)

const (
	project          = "iCyrene093/SingUI"
	releaseAPI       = "https://api.github.com/repos/" + project + "/releases/latest"
	releaseDownload  = "https://github.com/" + project + "/releases/download/"
	updateSocket     = "/run/singui-update.sock"
	updateRecord     = "/etc/singui/update.json"
	installedPanel   = "/opt/singui/current/singui"
	maxInstallerSize = 128 << 20
)

var versionParts = regexp.MustCompile(`^([0-9]+\.[0-9]+\.[0-9]+)(?:-?(alpha|beta|rc)(?:\.?([0-9]+))?)?$`)
var digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func normalizedVersion(s string) string {
	m := versionParts.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	v := "v" + m[1]
	if m[2] != "" {
		v += "-" + m[2]
	}
	if m[3] != "" {
		v += "." + m[3]
	}
	if !semver.IsValid(v) {
		return ""
	}
	return v
}

func newer(target, current string) bool {
	a, b := normalizedVersion(target), normalizedVersion(current)
	return a != "" && b != "" && semver.Compare(a, b) > 0
}

type updatePin struct {
	Current, Target, SHA256 string
}

func (p updatePin) valid() bool {
	return p.Current == panelVersion && newer(p.Target, p.Current) && digestPattern.MatchString(p.SHA256)
}

type panelRelease struct {
	updatePin
	Notes     string
	Published time.Time
	Size      int64
	Available bool
}
type updateTask struct {
	Target, Phase, Message string
	Time                   int64
}

func (j updateTask) active() bool {
	return j.Phase == "checking" || j.Phase == "downloading" || j.Phase == "installing"
}
func installerName() string {
	arch := runtime.GOARCH
	if arch == "arm" {
		arch = "armv7"
	}
	return "SingUI-linux-" + arch + ".run"
}

func releaseRequest(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "SingUI/"+panelVersion)
	client := http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		host := req.URL.Hostname()
		if len(via) > 4 || req.URL.Scheme != "https" || req.URL.User != nil || (host != "github.com" && host != "api.github.com" && !strings.HasSuffix(host, ".githubusercontent.com")) {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("无法连接 GitHub，请检查服务器网络后重试")
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		if resp.StatusCode == 403 || resp.StatusCode == 429 {
			return nil, errors.New("GitHub 限制了请求，请稍后重试")
		}
		return nil, fmt.Errorf("GitHub 请求失败（HTTP %d）", resp.StatusCode)
	}
	return resp, nil
}

func latestPanel(ctx context.Context, current string) (panelRelease, error) {
	ctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	resp, err := releaseRequest(ctx, releaseAPI)
	if err != nil {
		return panelRelease{}, err
	}
	defer resp.Body.Close()
	var r struct {
		Tag               string    `json:"tag_name"`
		Published         time.Time `json:"published_at"`
		Draft, Prerelease *bool
		Body              string
		Assets            []struct {
			Name, State, Digest string
			Size                int64
		}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	target := ""
	if err == nil && json.Unmarshal(body, &r) == nil && r.Draft != nil && !*r.Draft && r.Prerelease != nil && !*r.Prerelease && !r.Published.IsZero() && strings.HasPrefix(r.Tag, "v") {
		target = r.Tag[1:]
	}
	if normalizedVersion(target) == "" {
		return panelRelease{}, errors.New("未找到有效的 GitHub 正式发行版")
	}
	for _, asset := range r.Assets {
		sha, ok := strings.CutPrefix(asset.Digest, "sha256:")
		if asset.Name == installerName() && asset.State == "uploaded" && asset.Size > 0 && asset.Size <= maxInstallerSize && ok && digestPattern.MatchString(sha) {
			return panelRelease{updatePin{current, target, sha}, r.Body, r.Published, asset.Size, newer(target, current)}, nil
		}
	}
	return panelRelease{}, errors.New("当前架构缺少有效安装包或 SHA-256 校验信息")
}

func downloadPanel(ctx context.Context, r panelRelease, dst string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	resp, err := releaseRequest(ctx, releaseDownload+"v"+r.Target+"/"+installerName())
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("无法创建安装包，请检查磁盘空间")
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, hash), io.LimitReader(resp.Body, r.Size+1))
	if closeErr := f.Close(); err != nil || closeErr != nil || n != r.Size || hex.EncodeToString(hash.Sum(nil)) != r.SHA256 {
		return errors.New("下载不完整或 SHA-256 校验失败，未执行安装")
	}
	return nil
}

func readUpdate() updateTask {
	var job updateTask
	if b, err := os.ReadFile(updateRecord); err == nil {
		_ = json.Unmarshal(b, &job)
	}
	return job
}
func recordUpdate(job updateTask, gid int) error {
	raw, err := json.Marshal(job)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp("/etc/singui", ".update-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(raw); err == nil {
		err = f.Chown(0, gid)
	}
	if err == nil {
		err = f.Chmod(0640)
	}
	if closeErr := f.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), updateRecord)
}

func installed() bool {
	running, err := os.Stat("/proc/self/exe")
	disk, e := os.Stat(installedPanel)
	return err == nil && e == nil && os.SameFile(running, disk)
}

func installPanel(pin updatePin, phase func(string) error) error {
	// Independently obtain the authorized asset from the official repository.
	// The panel cannot supply a download URL, executable, or installer arguments.
	r, err := latestPanel(context.Background(), panelVersion)
	if err != nil {
		return err
	}
	if !pin.valid() || r.updatePin != pin || !installed() {
		return errors.New("发行版或本机版本已变化，请重新检查更新")
	}
	if err = phase("downloading"); err != nil {
		return err
	}
	dir, err := os.MkdirTemp("/opt/singui", ".upgrade-*")
	if err != nil {
		return errors.New("无法创建更新目录，请检查磁盘空间")
	}
	defer os.RemoveAll(dir)
	path := dir + "/panel.run"
	if err = downloadPanel(context.Background(), r, path); err != nil {
		return err
	}
	if err = phase("installing"); err != nil {
		return err
	}
	cmd := exec.Command("/bin/sh", path)
	cmd.Env = []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/root", "SINGUI_UPDATE_TARGET=" + pin.Target, "SINGUI_UPDATE_FROM=" + pin.Current}
	cmd.Dir = "/"
	cmd.Stderr = os.Stderr
	if cmd.Run() != nil || installed() {
		return errors.New("更新未完成，请检查磁盘、证书、安装锁和服务状态")
	}
	return nil
}

// Only the independent service runs as root. It accepts a version and digest
// on a local group-restricted socket and survives the panel service restart.
func runUpdater() error {
	if os.Geteuid() != 0 || !installed() {
		return errors.New("更新服务仅用于已安装的面板")
	}
	info, err := os.Stat("/etc/singui")
	if err != nil {
		return err
	}
	gid := int(info.Sys().(*syscall.Stat_t).Gid)
	lock, err := os.OpenFile("/run/singui-update.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return err
	}
	last := readUpdate()
	if last.active() {
		last.Phase, last.Message = "failed", "更新被中断，请重新检查版本"
		if last.Target == panelVersion {
			last.Phase, last.Message = "success", ""
		}
		if err = recordUpdate(last, gid); err != nil {
			return err
		}
	}
	os.Remove(updateSocket)
	ln, err := net.Listen("unix", updateSocket)
	if err != nil {
		return err
	}
	defer ln.Close()
	if err = os.Chown(updateSocket, 0, gid); err != nil {
		return err
	}
	if err = os.Chmod(updateSocket, 0660); err != nil {
		return err
	}
	busy := make(chan struct{}, 1)
	for {
		conn, err := ln.Accept()
		if err != nil {
			return err
		}
		conn.SetDeadline(time.Now().Add(2 * time.Second))
		var pin updatePin
		if json.NewDecoder(io.LimitReader(conn, 512)).Decode(&pin) != nil || !pin.valid() || !installed() {
			conn.Close()
			continue
		}
		select {
		case busy <- struct{}{}:
		default:
			json.NewEncoder(conn).Encode("busy")
			conn.Close()
			continue
		}
		job := updateTask{Target: pin.Target, Phase: "checking", Time: time.Now().Unix()}
		if err = recordUpdate(job, gid); err != nil {
			log.Print(err)
			conn.Close()
			<-busy
			continue
		}
		json.NewEncoder(conn).Encode("accepted")
		conn.Close()
		go func(pin updatePin, job updateTask) {
			defer func() { <-busy }()
			err := installPanel(pin, func(phase string) error {
				job.Phase = phase
				return recordUpdate(job, gid)
			})
			job.Phase = "success"
			if err != nil {
				job.Phase = "failed"
				job.Message = err.Error()
			}
			if err := recordUpdate(job, gid); err != nil {
				log.Print(err)
			}
			if !installed() {
				if err := syscall.Exec(installedPanel, []string{installedPanel, "-update-service"}, os.Environ()); err != nil {
					log.Print(err)
				}
			}
		}(pin, job)
	}
}

func requestUpdate(pin updatePin) error {
	conn, err := net.DialTimeout("unix", updateSocket, 2*time.Second)
	if err != nil {
		return errors.New("更新服务不可用，请在服务器重新执行一键安装命令")
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	var result string
	if json.NewEncoder(conn).Encode(pin) != nil || json.NewDecoder(conn).Decode(&result) != nil {
		return errors.New("更新服务未接受请求，请重新检查版本")
	}
	if result != "accepted" {
		return errors.New("已有更新任务正在执行")
	}
	return nil
}

func panelUpdateAPI(w http.ResponseWriter, r *http.Request, action, current string, managed bool) {
	resp := Object{"Current": current, "Legacy": newer("0.2.1alpha", current)}
	// Keep reading the job while the installer switches the current symlink
	// and the previous panel process is still serving its last requests.
	if managed {
		info, err := os.Stat(updateSocket)
		resp["Supported"] = err == nil && info.Mode()&os.ModeSocket != 0
		job := readUpdate()
		if job.active() && resp["Supported"] != true && time.Since(time.Unix(job.Time, 0)) > 10*time.Minute {
			job.Phase, job.Message = "failed", "更新服务已中断，请检查服务状态"
		}
		resp["Job"] = job
	}
	switch {
	case r.Method == "GET" && action == "panel-check":
		release, err := latestPanel(r.Context(), current)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		resp["Release"] = release
	case r.Method == "POST" && action == "panel-update":
		var pin updatePin
		if resp["Supported"] != true || decode(r, &pin) != nil || !pin.valid() {
			http.Error(w, "当前安装不支持更新或版本无效，请重新检查", 400)
			return
		}
		if err := requestUpdate(pin); err != nil {
			http.Error(w, err.Error(), 409)
			return
		}
		resp["Job"] = readUpdate()
	case r.Method != "GET" || action != "panel-update":
		http.NotFound(w, r)
		return
	}
	send(w, resp)
}
