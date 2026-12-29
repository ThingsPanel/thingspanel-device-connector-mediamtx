package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
)

// Only the allow-listed, read-only path-list endpoint is called.
type pathState struct {
	Name        string            `json:"name"`
	Ready       *bool             `json:"ready"`
	Online      *bool             `json:"online"`
	Available   *bool             `json:"available"`
	ReaderCount *uint64           `json:"readerCount"`
	Readers     []json.RawMessage `json:"readers"`
}

func (p pathState) ready() bool {
	if p.Online != nil {
		return *p.Online
	}
	return p.Ready != nil && *p.Ready
}
func (p pathState) readers() uint64 {
	if p.ReaderCount != nil {
		return *p.ReaderCount
	}
	return uint64(len(p.Readers))
}

type serviceClient struct {
	base, username, password, bearer string
	http                             *http.Client
}

func endpoint(raw string) (string, error) {
	u, e := url.Parse(strings.TrimSpace(raw))
	if e != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return "", errors.New("URL must be absolute HTTP(S), without credentials, query or fragment")
	}
	for _, s := range strings.Split(u.Path, "/") {
		if s == "." || s == ".." {
			return "", errors.New("URL cannot contain dot segments")
		}
	}
	return strings.TrimRight(u.String(), "/"), nil
}
func newServiceClient(cfg map[string]any) (*serviceClient, error) {
	base, e := endpoint(value(cfg, "base_url"))
	if e != nil {
		return nil, fmt.Errorf("base_url: %w", e)
	}
	user, pass, bearer := value(cfg, "username"), secret(cfg, "password"), secret(cfg, "api_key")
	if bearer != "" && (user != "" || pass != "") {
		return nil, errors.New("use either Basic credentials or bearer token")
	}
	if (user == "") != (pass == "") {
		return nil, errors.New("Basic username and password must be supplied together")
	}
	for _, k := range []string{"hls_base_url", "webrtc_base_url"} {
		if value(cfg, k) != "" {
			if _, e = endpoint(value(cfg, k)); e != nil {
				return nil, fmt.Errorf("%s: %w", k, e)
			}
		}
	}
	return &serviceClient{base: base, username: user, password: pass, bearer: bearer, http: &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (c *serviceClient) paths(ctx context.Context) ([]pathState, error) {
	all := []pathState{}
	names := map[string]bool{}
	for page := 0; page < 100; page++ {
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/v3/paths/list?page=%d&itemsPerPage=100", c.base, page), nil)
		if e != nil {
			return nil, errors.New("cannot create Control API request")
		}
		if c.bearer != "" {
			req.Header.Set("Authorization", "Bearer "+c.bearer)
		} else if c.username != "" {
			req.SetBasicAuth(c.username, c.password)
		}
		resp, e := c.http.Do(req)
		if e != nil {
			return nil, errors.New("Control API unavailable (network, timeout or TLS)")
		}
		b, e := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024+1))
		resp.Body.Close()
		if resp.StatusCode != 200 {
			return nil, fmt.Errorf("Control API HTTP %d", resp.StatusCode)
		}
		if e != nil || len(b) > 8*1024*1024 {
			return nil, errors.New("invalid or oversized Control API response")
		}
		var out struct {
			Items     []pathState `json:"items"`
			PageCount *int        `json:"pageCount"`
		}
		if json.Unmarshal(b, &out) != nil || out.Items == nil || len(out.Items) > 100 || len(all)+len(out.Items) > 10000 || out.PageCount == nil || *out.PageCount < 0 || *out.PageCount > 100 || (*out.PageCount == 0 && len(out.Items) > 0) {
			return nil, errors.New("invalid Control API path-list schema or pagination limit")
		}
		for _, p := range out.Items {
			if !validPath(p.Name) || names[p.Name] {
				return nil, errors.New("invalid or duplicate MediaMTX path")
			}
			names[p.Name] = true
			all = append(all, p)
		}
		if page+1 >= *out.PageCount {
			return all, nil
		}
	}
	return nil, errors.New("Control API pagination limit exceeded")
}
func validPath(path string) bool {
	if len(path) == 0 || len(path) > 1024 || strings.ContainsAny(path, "\\?#") {
		return false
	}
	for _, r := range path {
		if unicode.IsControl(r) {
			return false
		}
	}
	for _, part := range strings.Split(path, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}
func playback(cfg map[string]any, path string) map[string]any {
	result := map[string]any{}
	if !validPath(path) {
		return result
	}
	parts := strings.Split(path, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	escaped := strings.Join(parts, "/")
	for _, kind := range []string{"hls", "webrtc"} {
		raw := value(cfg, kind+"_base_url")
		if raw == "" {
			continue
		}
		base, e := endpoint(raw)
		if e != nil {
			continue
		}
		result[kind+"_url"] = base + "/" + escaped + "/"
		if kind == "hls" {
			result["hls_playlist_url"] = base + "/" + escaped + "/index.m3u8"
		} else {
			result["whep_url"] = base + "/" + escaped + "/whep"
		}
	}
	return result
}
func deviceNumber(server, path string) string {
	sum := sha256.Sum256([]byte(server + "\x00" + path))
	return fmt.Sprintf("mtx-%x", sum[:12])
}
func observation(cfg map[string]any, paths []pathState, pollErr error) map[string]any {
	out := map[string]any{"observed_at": time.Now().UTC().Format(time.RFC3339Nano), "api_reachable": 0, "poll_state": "api_error"}
	if pollErr != nil {
		return out
	}
	out["api_reachable"] = 1
	out["path_present"] = 0
	out["ready"] = 0
	out["reader_count"] = uint64(0)
	out["poll_state"] = "path_missing"
	for _, p := range paths {
		if p.Name != value(cfg, "remote_id") {
			continue
		}
		out["path_present"] = 1
		out["poll_state"] = "not_ready"
		if p.ready() {
			out["ready"] = 1
			out["poll_state"] = "ready"
		}
		out["reader_count"] = p.readers()
		if p.Available != nil {
			out["available"] = *p.Available
		}
		break
	}
	for k, v := range playback(cfg, value(cfg, "remote_id")) {
		out[k] = v
	}
	return out
}
