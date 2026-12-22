package scenraview

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// Tool names for reading project files, patching designs or flows, writing
// validated config/locale/asset files, and moving or deleting project files.
const (
	ToolReadFile    = "read_file"
	ToolPatchDesign = "patch_design"
	ToolPatchFlow   = "patch_flow"
	ToolWriteAsset  = "write_asset"
	ToolMoveFile    = "move_file"
	ToolDeleteFile  = "delete_file"
)

const maxReadFileBytes = 256 << 10

// resolveProjectPath validates that path lies inside the open project (blocking
// traversal and escaping symlinks) and returns its absolute path, cleaned
// slash-separated project-relative path, and project root.
func (e *Editor) resolveProjectPath(path string) (abs, rel, root string, err error) {
	dir := e.folder.GetUntracked()
	if dir == "" {
		return "", "", "", errors.New("no folder is open")
	}
	root = projectRoot(dir, e.project.GetUntracked())
	if strings.TrimSpace(path) == "" {
		return "", "", "", errors.New("path is required")
	}
	inProj, ok := e.inProject(path)
	if !ok {
		return "", "", "", errors.New(strings.TrimSuffix(inProj, "."))
	}
	local := filepath.FromSlash(inProj)
	if filepath.IsAbs(inProj) || !filepath.IsLocal(local) {
		return "", "", "", fmt.Errorf("%s is not a path in %s, the project Scenra shows of the folder", path, root)
	}
	rel = filepath.ToSlash(filepath.Clean(local))
	if rel == "." || rel == "" {
		return "", "", "", fmt.Errorf("%s is a folder", path)
	}
	abs = filepath.Join(root, filepath.FromSlash(rel))
	if !within(realPath(root), realPath(abs)) {
		return "", "", "", fmt.Errorf("%s leads out of %s through a link", rel, root)
	}
	return abs, rel, root, nil
}

// readProjectFile returns the live content of the shown .scenra file (with a
// header note when unsaved) or the UTF-8 contents of a file in the open
// project. The boolean reports failure.
func (e *Editor) readProjectFile(path string) (string, bool) {
	abs, rel, _, err := e.resolveProjectPath(path)
	if err != nil {
		return err.Error(), true
	}
	d := e.shown()
	if d.path != "" && (d.path == abs || sameFile(d.path, abs)) {
		if core.Untracked(e.cx, d.unread) {
			return fmt.Sprintf("%s has never parsed: %s", rel, d.broken.GetUntracked()), true
		}
		content := d.doc.GetUntracked().Format()
		if d.dirty.GetUntracked() && !d.gone {
			return fmt.Sprintf("# %s (unsaved changes in editor)\n%s", rel, content), false
		}
		return content, false
	}
	info, err := os.Stat(abs)
	if err != nil {
		return fmt.Sprintf("There is no %s in the project.", rel), true
	}
	if info.IsDir() {
		return fmt.Sprintf("%s is a folder.", rel), true
	}
	if info.Size() > maxReadFileBytes {
		return fmt.Sprintf("%s is %d bytes, exceeding the %d byte read limit.", rel, info.Size(), maxReadFileBytes), true
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return fmt.Sprintf("Could not read %s: %v", rel, err), true
	}
	if len(data) > maxReadFileBytes {
		return fmt.Sprintf("%s is %d bytes, exceeding the %d byte read limit.", rel, len(data), maxReadFileBytes), true
	}
	if isBinaryData(data) {
		return fmt.Sprintf("%s appears to be a binary file (%d bytes) and cannot be read as text.", rel, len(data)), true
	}
	return string(data), false
}

// patchDesignAsked applies ops to screenID of the Scenra design or component
// file at path, formats the result, and writes it through the editor.
func (e *Editor) patchDesignAsked(path, screenID string, ops []flowfile.DesignPatchOp, force bool) (abs, said string, err error) {
	return e.applyFilePatch(path, force, func(f flowfile.File) (flowfile.File, int, error) {
		next, err := flowfile.ApplyDesignPatch(f, screenID, ops)
		return next, len(ops), err
	})
}

// patchFlowAsked applies ops to flowID of the Scenra flow file at path, formats
// the result, and writes it through the editor.
func (e *Editor) patchFlowAsked(path, flowID string, ops []flowfile.FlowPatchOp, force bool) (abs, said string, err error) {
	return e.applyFilePatch(path, force, func(f flowfile.File) (flowfile.File, int, error) {
		next, err := flowfile.ApplyFlowPatch(f, flowID, ops)
		return next, len(ops), err
	})
}

func (e *Editor) applyFilePatch(path string, force bool, apply func(flowfile.File) (flowfile.File, int, error)) (abs, said string, err error) {
	inProj, ok := e.inProject(path)
	if !ok {
		return "", "", errors.New(strings.TrimSuffix(inProj, "."))
	}
	targetAbs, rel, err := e.target(inProj)
	if err != nil {
		return "", "", err
	}
	d := e.shown()
	isShown := d.path != "" && (d.path == targetAbs || sameFile(d.path, targetAbs))
	var f flowfile.File
	if isShown {
		if core.Untracked(e.cx, d.unread) {
			return "", "", fmt.Errorf("%s has never parsed: %s", rel, d.broken.GetUntracked())
		}
		f = d.doc.GetUntracked()
	} else {
		raw, err := os.ReadFile(targetAbs)
		if err != nil {
			return "", "", fmt.Errorf("there is no %s in the project", rel)
		}
		f, err = flowfile.Parse(string(raw))
		if err != nil {
			return "", "", fmt.Errorf("%s does not parse: %w", rel, err)
		}
	}
	// Apply and validate the patch before saving any unsaved edits or writing disk.
	next, count, err := apply(f)
	if err != nil {
		return "", "", err
	}
	formatted := next.Format()
	if _, err := flowfile.Parse(formatted); err != nil {
		return "", "", fmt.Errorf("%s was not written, as the patched file does not parse: %w", rel, err)
	}
	if err := e.guardMutation(force, "writing"); err != nil {
		return "", "", err
	}
	abs, _, err = e.write(rel, []byte(formatted))
	if err != nil {
		return "", "", err
	}
	if e.shown().path == abs {
		return abs, fmt.Sprintf("Scenra patched %s (%d ops) and shows it.", e.rel(abs), count), nil
	}
	return abs, fmt.Sprintf("Scenra patched %s (%d ops).", e.rel(abs), count), nil
}

// writeAssetAsked validates and atomically writes variables.yaml, motion.yaml,
// .scenra-map.yaml, .scenra-lib.yaml, locales/*.yaml, or a non-.scenra file
// under assets/.
func (e *Editor) writeAssetAsked(path string, data []byte, isBase64 bool) (abs, said string, err error) {
	abs, rel, _, err := e.resolveProjectPath(path)
	if err != nil {
		return "", "", err
	}
	if !isAllowedAssetPath(rel) {
		return "", "", fmt.Errorf("%s is not a writable asset or config path (allowed: %s, %s, %s, %s, %s/*.yaml, %s/**)",
			rel, flowfile.VariablesFile, flowfile.MotionFile, flowfile.CodeMapFile, LibraryFile, flowfile.LocalesDir, flowfile.AssetsDir)
	}
	if info, err := os.Stat(abs); err == nil && info.IsDir() {
		return "", "", fmt.Errorf("%s is a folder", rel)
	}
	payload := data
	if isBase64 {
		clean := strings.Map(func(r rune) rune {
			if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
				return -1
			}
			return r
		}, string(data))
		payload, err = base64.StdEncoding.DecodeString(clean)
		if err != nil {
			return "", "", fmt.Errorf("invalid base64 data for %s: %w", rel, err)
		}
	}
	if err := validateAssetContent(rel, payload); err != nil {
		return "", "", fmt.Errorf("%s was not written: %w", rel, err)
	}
	_, statErr := os.Stat(abs)
	made := errors.Is(statErr, fs.ErrNotExist)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return "", "", err
	}
	if err := writeBytesAtomic(abs, payload, 0o644); err != nil {
		return "", "", err
	}
	e.scanNow()
	if made {
		return abs, fmt.Sprintf("Scenra made %s.", rel), nil
	}
	return abs, fmt.Sprintf("Scenra wrote %s.", rel), nil
}

// moveFileAsked moves a file inside the project, updating the shown document
// when the open .scenra file moves and triggering a rescan.
func (e *Editor) moveFileAsked(from, to string, force bool) (said string, err error) {
	srcAbs, srcRel, _, err := e.resolveProjectPath(from)
	if err != nil {
		return "", err
	}
	dstAbs, dstRel, _, err := e.resolveProjectPath(to)
	if err != nil {
		return "", err
	}
	srcInfo, err := os.Lstat(srcAbs)
	if err != nil {
		return "", fmt.Errorf("there is no %s in the project", srcRel)
	}
	if srcInfo.IsDir() {
		return "", fmt.Errorf("%s is a folder and cannot be moved", srcRel)
	}
	if srcAbs == dstAbs {
		return fmt.Sprintf("%s is already at %s.", srcRel, dstRel), nil
	}
	if dstLInfo, dstErr := os.Lstat(dstAbs); dstErr == nil {
		if dstStat, err := os.Stat(dstAbs); err == nil && dstStat.IsDir() {
			return "", fmt.Errorf("%s is a folder", dstRel)
		}
		if !force && !os.SameFile(srcInfo, dstLInfo) {
			return "", fmt.Errorf("%s already exists; pass force to overwrite it", dstRel)
		}
	}
	if err := e.guardMutation(force, "moving"); err != nil {
		return "", err
	}
	d := e.shown()
	wasShown := d.path != "" && (d.path == srcAbs || sameFile(d.path, srcAbs))
	if err := os.MkdirAll(filepath.Dir(dstAbs), 0o755); err != nil {
		return "", err
	}
	if err := renameWithRetry(srcAbs, dstAbs); err != nil {
		return "", err
	}
	if wasShown {
		if filepath.Ext(dstAbs) == ".scenra" {
			d.dirty.Set(false)
			d.gone = true
			e.setShownGone(d, true)
			if err := e.OpenPath(dstAbs); err != nil {
				e.scanNow()
				return "", fmt.Errorf("moved %s to %s, but could not open it: %w", srcRel, dstRel, err)
			}
		} else {
			d.dirty.Set(false)
			e.lost(d)
		}
	}
	e.scanNow()
	return fmt.Sprintf("Scenra moved %s to %s.", srcRel, dstRel), nil
}

// deleteFileAsked deletes a file inside the project and refreshes editor state.
func (e *Editor) deleteFileAsked(path string, force bool) (said string, err error) {
	abs, rel, _, err := e.resolveProjectPath(path)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return "", fmt.Errorf("there is no %s in the project", rel)
	}
	if info.IsDir() {
		return "", fmt.Errorf("%s is a folder and cannot be deleted", rel)
	}
	d := e.shown()
	isShown := d.path != "" && (d.path == abs || sameFile(d.path, abs))
	unsaved := d.dirty.GetUntracked() && !d.gone
	if !force {
		if unsaved {
			return "", fmt.Errorf("%s has changes the user has not saved; save them, or force deleting", e.rel(d.path))
		}
		if e.agentAtWork() {
			return "", errors.New("an agent is at work in the folder; wait for it to finish, or force deleting")
		}
	} else if unsaved && !isShown {
		if err := e.store(d); err != nil {
			return "", fmt.Errorf("%s could not be saved: %w", e.rel(d.path), err)
		}
	}
	if err := os.Remove(abs); err != nil {
		return "", err
	}
	if isShown {
		d.dirty.Set(false)
		e.lost(d)
	}
	e.scanNow()
	return fmt.Sprintf("Scenra deleted %s.", rel), nil
}

func (e *Editor) guardMutation(force bool, verb string) error {
	d := e.shown()
	unsaved := d.dirty.GetUntracked() && !d.gone
	if !force {
		if unsaved {
			return fmt.Errorf("%s has changes the user has not saved; save them, or force %s, which saves them first", e.rel(d.path), verb)
		}
		if e.agentAtWork() {
			return fmt.Errorf("an agent is at work in the folder; wait for it to finish, or force %s", verb)
		}
	}
	if unsaved {
		if err := e.store(d); err != nil {
			return fmt.Errorf("%s could not be saved: %w", e.rel(d.path), err)
		}
	}
	return nil
}

func isAllowedAssetPath(rel string) bool {
	switch {
	case rel == flowfile.VariablesFile, rel == flowfile.MotionFile, rel == flowfile.CodeMapFile, rel == LibraryFile:
		return true
	case flowfile.IsLocale(rel):
		return true
	case strings.HasPrefix(rel, flowfile.AssetsDir+"/"):
		return !strings.EqualFold(filepath.Ext(rel), ".scenra")
	default:
		return false
	}
}

func validateAssetContent(rel string, data []byte) error {
	switch {
	case rel == flowfile.VariablesFile:
		_, err := flowfile.ParseVariables(data)
		return err
	case rel == flowfile.MotionFile:
		_, err := flowfile.ParseMotion(data)
		return err
	case rel == flowfile.CodeMapFile:
		_, err := flowfile.ParseCodeMap(data)
		return err
	case rel == LibraryFile:
		_, err := ParseLibraryManifest(data)
		return err
	case flowfile.IsLocale(rel):
		_, err := flowfile.ParseLocale(data)
		return err
	default:
		return nil
	}
}

func isBinaryData(data []byte) bool {
	sample := data
	if len(sample) > 8192 {
		sample = sample[:8192]
	}
	if bytes.IndexByte(sample, 0) >= 0 {
		return true
	}
	return !utf8.Valid(data)
}

func writeBytesAtomic(path string, data []byte, mode fs.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".scenra-*")
	if err != nil {
		return err
	}
	if mode == 0 {
		mode = 0o644
		if info, err := os.Stat(path); err == nil {
			mode = info.Mode().Perm()
		}
	}
	err = tmp.Chmod(mode)
	if err == nil {
		_, err = tmp.Write(data)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = renameWithRetry(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

func renameWithRetry(src, dst string) error {
	err := os.Rename(src, dst)
	// A reader of either file can briefly block replacement on Windows.
	const sharingViolation = syscall.Errno(32)
	for range 5 {
		if runtime.GOOS != "windows" || !(errors.Is(err, fs.ErrPermission) || errors.Is(err, sharingViolation)) {
			break
		}
		time.Sleep(10 * time.Millisecond)
		err = os.Rename(src, dst)
	}
	return err
}
