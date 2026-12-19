package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo-agio/agent"
	"github.com/nsgo-dev/nsgo/core"
)

// Session is a running Scenra as its clients find it: its process, the URL of its control server and the token that server takes, and whether it is a development build, of nsgo dev or nsgo test.
type Session struct {
	PID         int    `json:"pid"`
	URL         string `json:"url"`
	Token       string `json:"token"`
	Development bool   `json:"development"`
}

// server is how a client calls the session's control server.
func (s Session) server() agent.MCPServer {
	return agent.MCPServer{Name: "scenra-control", URL: s.URL, Headers: map[string]string{"Authorization": "Bearer " + s.Token}}
}

// Dir is the directory where running apps publish their sessions, a file each, which tests point elsewhere. It is in the user's own configuration directory, not NSGo's data directory, since no API gives that outside a running app.
var Dir = func() (string, error) {
	id := core.App().ID
	if id == "" {
		return "", errors.New("the app has no ID, as only the nsgo tool builds one in")
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, id, "control"), nil
}

// Publish writes s where clients find it, readable only by the user, and returns what removes it again. The file is written whole before it gets its name, so a client never reads half of it.
func Publish(s Session) (remove func(), err error) {
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// MkdirAll leaves the mode of a folder already there alone.
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	data, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(dir, ".session-*")
	if err != nil {
		return nil, err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return nil, err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	// The process's ID names the file, and the random part of the temporary name keeps two windows' files, or two tests' in one process, apart.
	path := filepath.Join(dir, strconv.Itoa(s.PID)+"-"+strings.TrimPrefix(filepath.Base(tmp), ".session-")+".json")
	if err := os.Rename(tmp, path); err != nil {
		return nil, err
	}
	return func() { os.Remove(path) }, nil
}

// sessions are the sessions published, those of development builds first when dev is set and last otherwise, removing those whose process is gone.
func sessions(dev bool) ([]Session, error) {
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Session
	for _, en := range entries {
		name := en.Name()
		if en.IsDir() || strings.HasPrefix(name, ".") || filepath.Ext(name) != ".json" {
			continue
		}
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var s Session
		if json.Unmarshal(data, &s) != nil || s.PID <= 0 || s.URL == "" {
			continue
		}
		if !alive(s.PID) {
			os.Remove(path)
			continue
		}
		out = append(out, s)
	}
	slices.SortStableFunc(out, func(a, b Session) int {
		switch {
		case a.Development == b.Development:
			return 0
		case a.Development == dev:
			return -1
		default:
			return 1
		}
	})
	return out, nil
}
