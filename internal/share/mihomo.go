// SPDX-License-Identifier: GPL-3.0-or-later
// Adapted from MetaCubeX/mihomo v1.19.35 common/convert/{base64,v}.go.
// SingUI converts a single link to both target formats, with no logging,
// randomly generated headers or dependencies on the proxy runtime.
package share

import (
	"encoding/base64"
	"errors"
	"net/url"
	"strconv"
	"strings"
)

func decodeBase64(s string) (decoded []byte, err error) {
	if len(s)%4 == 0 {
		if decoded, err = base64.StdEncoding.DecodeString(s); err == nil {
			return
		}
		if decoded, err = base64.URLEncoding.DecodeString(s); err == nil {
			return
		}
	} else {
		if decoded, err = base64.RawStdEncoding.DecodeString(s); err == nil {
			return
		}
		if decoded, err = base64.RawURLEncoding.DecodeString(s); err == nil {
			return
		}
	}
	return nil, errors.New("invalid base64-encoded string")
}

func transport(query url.Values, proxy, out object) error {
	network := strings.ToLower(query.Get("type"))
	if network == "" {
		network = "tcp"
	}
	fakeType := strings.ToLower(query.Get("headerType"))
	if network == "tcp" && fakeType != "" && fakeType != "none" && fakeType != "http" {
		return errors.New("不支持此 TCP 伪装方式")
	}
	if network == "tcp" && fakeType == "http" {
		network = "http"
	} else if network == "http" {
		network = "h2"
	}
	proxy["network"] = network
	switch network {
	case "tcp":
		return nil
	case "http":
		headers := make(map[string]any)
		httpOpts := make(map[string]any)
		httpOpts["path"] = []string{"/"}

		if host := query.Get("host"); host != "" {
			headers["Host"] = []string{host}
		}

		if method := query.Get("method"); method != "" {
			httpOpts["method"] = method
		}

		if path := query.Get("path"); path != "" {
			httpOpts["path"] = []string{path}
		}
		httpOpts["headers"] = headers
		proxy["http-opts"] = httpOpts
		t := object{"type": "http", "path": httpOpts["path"].([]string)[0]}
		if h := query.Get("host"); h != "" {
			t["host"] = []string{h}
		}
		if m := query.Get("method"); m != "" {
			t["method"] = m
		}
		out["transport"] = t

	case "h2":
		h2Opts := make(map[string]any)
		h2Opts["path"] = "/"
		if path := query.Get("path"); path != "" {
			h2Opts["path"] = path
		}
		if host := query.Get("host"); host != "" {
			h2Opts["host"] = []string{host}
		}
		proxy["h2-opts"] = h2Opts
		t := object{"type": "http", "path": h2Opts["path"]}
		if h, ok := h2Opts["host"]; ok {
			t["host"] = h
		}
		out["transport"] = t

	case "ws", "httpupgrade":
		headers := make(map[string]any)
		wsOpts := make(map[string]any)
		if host := query.Get("host"); host != "" {
			headers["Host"] = host
		}
		wsOpts["path"] = valueOr(query.Get("path"), "/")
		wsOpts["headers"] = headers
		if network == "httpupgrade" {
			proxy["network"] = "ws"
			wsOpts["v2ray-http-upgrade"] = true
		}

		if earlyData := query.Get("ed"); earlyData != "" {
			med, err := strconv.Atoi(earlyData)
			if err != nil || med < 0 || med > 65535 {
				return errors.New("WebSocket 早期数据长度无效")
			}
			switch network {
			case "ws":
				wsOpts["max-early-data"] = med
				wsOpts["early-data-header-name"] = "Sec-WebSocket-Protocol"
			case "httpupgrade":
				wsOpts["v2ray-http-upgrade-fast-open"] = true
			}
		}
		if earlyDataHeader := query.Get("eh"); earlyDataHeader != "" {
			wsOpts["early-data-header-name"] = earlyDataHeader
		}

		proxy["ws-opts"] = wsOpts
		t := object{"type": network, "path": wsOpts["path"]}
		if network == "httpupgrade" {
			if host := query.Get("host"); host != "" {
				t["host"] = host
			}
		} else {
			if len(headers) > 0 {
				t["headers"] = headers
			}
			if ed, ok := wsOpts["max-early-data"]; ok {
				t["max_early_data"] = ed
			}
			if eh, ok := wsOpts["early-data-header-name"]; ok {
				t["early_data_header_name"] = eh
			}
		}
		out["transport"] = t

	case "grpc":
		grpcOpts := make(map[string]any)
		grpcOpts["grpc-service-name"] = query.Get("serviceName")
		proxy["grpc-opts"] = grpcOpts
		out["transport"] = object{"type": "grpc", "service_name": query.Get("serviceName")}

	default:
		return errors.New("不支持此传输方式")
	}
	return nil
}
