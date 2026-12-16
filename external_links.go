package main

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"singui/internal/share"
)

// Derived only on configuration load or apply. The database, backups and API
// still contain just the original links. Profiles clone the top-level maps.
type externalLink struct {
	share.Node
	err error
}

func parseExternalLink(link string) externalLink {
	node, err := share.Parse(link)
	if err == nil && prepareSSOutbound(node.SingBox) != nil {
		err = errors.New("SS2022 密钥长度或编码无效")
	}
	return externalLink{node, err}
}

func (u *User) prepareLinks() error {
	u.attached = nil
	for j, link := range u.Links {
		entry := parseExternalLink(link)
		if entry.err != nil {
			// Retain links accepted by older versions in raw and Base64
			// feeds, including protocols with non-portable extensions.
			a, err := url.Parse(link)
			if err != nil || a.Host == "" || strings.ContainsAny(link, "\r\n") || !slices.Contains([]string{"ss", "vless", "vmess", "trojan", "anytls", "tuic", "hysteria2", "hy2", "socks", "http", "https"}, a.Scheme) {
				return fmt.Errorf("用户 %s 的第 %d 个外部节点无效，%w", u.Name, j+1, entry.err)
			}
		}
		u.attached = append(u.attached, entry)
	}
	return nil
}

// A pre-existing raw-only link must not block unrelated edits after upgrade.
func (c Config) validateLinkChanges(old Config) error {
	type key struct{ userID, link string }
	var existing map[key]int
	for _, u := range c.Users {
		for j, entry := range u.attached {
			if entry.err == nil {
				continue
			}
			if existing == nil {
				existing = make(map[key]int)
				for _, before := range old.Users {
					for _, link := range before.Links {
						existing[key{before.ID, link}]++
					}
				}
			}
			k := key{u.ID, u.Links[j]}
			if existing[k] == 0 {
				return fmt.Errorf("用户 %s 的第 %d 个外部节点无效，%w", u.Name, j+1, entry.err)
			}
			existing[k]--
		}
	}
	return nil
}

func (c Config) skippedLinks() map[string]int {
	counts := make(map[string]int)
	for _, u := range c.Users {
		for _, link := range u.attached {
			if link.err != nil {
				counts[u.ID]++
			}
		}
	}
	return counts
}

func previewLinks(w http.ResponseWriter, r *http.Request) {
	var data struct{ Links []string }
	if decode(r, &data) != nil {
		http.Error(w, "请检查外部节点列表", 400)
		return
	}
	type result struct{ Name, Type, Error string }
	results := make([]result, len(data.Links))
	for i, link := range data.Links {
		entry := parseExternalLink(link)
		if entry.err != nil {
			results[i].Error = entry.err.Error()
		} else {
			results[i].Name = entry.Name
			results[i].Type = str(entry.SingBox, "type")
		}
	}
	send(w, results)
}

// Resolve name collisions after group filtering, so invisible nodes do not
// affect a user's names or the references in their selector / URL test.
func appendExternal(outs []Object, tags []string, links []externalLink, clash bool) ([]Object, []string, int) {
	used := make(map[string]int, len(tags)+len(links))
	for _, name := range tags {
		used[name] = 1
	}
	skipped := 0
	for _, link := range links {
		if link.err != nil {
			skipped++
			continue
		}
		name := link.Name
		for used[name] != 0 {
			used[link.Name]++
			name = fmt.Sprintf("%s (%d)", link.Name, used[link.Name])
		}
		used[name] = 1
		tags = append(tags, name)
		var node Object
		if clash {
			node = maps.Clone(link.Clash)
		} else {
			node = maps.Clone(link.SingBox)
			node["tag"] = name
		}
		outs = append(outs, node)
	}
	return outs, tags, skipped
}
