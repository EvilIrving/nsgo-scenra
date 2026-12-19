package models

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/nsgo-dev/headless-kiln/apps/kiln/pkg/kilncli"
)

// LinkKiln gives the agents an app starts the full kiln command line from the app's own copy of Kiln, so Kiln is linked once: it returns a directory to put before the agents' PATH, holding a kiln that starts this executable, which runs as kiln because its main calls kilncli.Dispatch first. Agents learn Kiln's workflow from kiln skill, the skill of the same version.
//
// The directory is under dir, the app's own, in a folder named after this executable's path, since every copy of the app shares dir and kilncli.Link takes the entry for the executable calling it: an installed app and a development build running side by side each keep their own, and an app moved or updated in place repairs its entry at its next start. Each folder records the executable it was made for, and folders whose executable is gone, as after a development build was removed, go: on Windows the entry is a hard link or copy that keeps the executable's bytes alive and never dangles, so only the record tells. Any app linking Kiln may call it.
func LinkKiln(dir string) (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		self = resolved
	}
	sum := sha256.Sum256([]byte(self))
	key := hex.EncodeToString(sum[:6])
	pruneKilns(dir, key)
	bin, err := kilncli.Link(filepath.Join(dir, key))
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, key, kilnTarget), []byte(self), 0o644); err != nil {
		return "", err
	}
	return bin, nil
}

// kilnTarget names the file in each folder of LinkKiln's dir that holds the path of the executable the folder's kiln starts.
const kilnTarget = ".target"

// pruneKilns removes the folders of dir but keep whose executable is gone: the one their target file names, or for a folder without one the one its kiln symlink points at.
func pruneKilns(dir, keep string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || e.Name() == keep {
			continue
		}
		folder := filepath.Join(dir, e.Name())
		target := filepath.Join(folder, "kiln")
		if b, err := os.ReadFile(filepath.Join(folder, kilnTarget)); err == nil {
			target = string(b)
		} else if _, err := os.Lstat(target); err != nil {
			continue
		}
		if _, err := os.Stat(target); errors.Is(err, fs.ErrNotExist) {
			os.RemoveAll(folder)
		}
	}
}
