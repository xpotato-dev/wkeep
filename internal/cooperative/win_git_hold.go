//go:build windows && amd64

package cooperative

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type gitProof struct {
	Phase    string        `json:"phase"`
	Physical observedChild `json:"physical"`
	Metadata observedChild `json:"metadata"`
}
type gitStart struct {
	StartedAt int64 `json:"started_at"`
}

func safeWinGitTree(root string) bool {
	var count int
	var total int64
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		count++
		if count > 4096 {
			return os.ErrInvalid
		}
		rel, e := filepath.Rel(root, path)
		if e != nil {
			return e
		}
		rel = strings.ToLower(filepath.ToSlash(rel))
		if strings.HasSuffix(rel, "/.git") || strings.HasSuffix(rel, "/.gitattributes") || rel == ".gitattributes" || rel == ".gitmodules" ||
			rel == ".git/objects/info/alternates" || rel == ".git/objects/info/http-alternates" || rel == ".git/commondir" || rel == ".git/gitdir" || rel == ".git/config.worktree" || rel == ".git/info/attributes" {
			return os.ErrPermission
		}
		name, e := syscall.UTF16PtrFromString(path)
		if e != nil {
			return e
		}
		attr, e := syscall.GetFileAttributes(name)
		if e != nil || attr&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return os.ErrPermission
		}
		if entry.IsDir() {
			return nil
		}
		if attr&syscall.FILE_ATTRIBUTE_DIRECTORY != 0 {
			return os.ErrPermission
		}
		// Relative native open rejects a reparse or hard-linked file, even before
		// the existing read-only Git recipe sees it. No file contents are read here.
		p, a, n, e := parents(path)
		if e != nil {
			return e
		}
		defer closeFiles(a)
		f, e := mWinOpen(p, n, false, ntReadAttributes|ntReadControl|ntSynchronize)
		if e != nil {
			return e
		}
		defer f.file.Close()
		owner, e := winIsolatedUser()
		if e != nil || !winIsolatedACL(f.file, owner) {
			return os.ErrPermission
		}
		info, e := f.file.Stat()
		if e != nil || !info.Mode().IsRegular() || info.Size() > 16*1024*1024 {
			return os.ErrPermission
		}
		total += info.Size()
		if total > 64*1024*1024 {
			return os.ErrPermission
		}
		return nil
	}) == nil
}
func heldGitWindows(a []string, in io.Reader, out io.Writer) int {
	if len(a) != 3 || len(a[0]) != 64 || !validLogical.MatchString(a[1]) || !validLogical.MatchString(a[2]) || a[1] == a[2] || !ordinaryWindowsToken() {
		return 3
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return 3
	}
	loc := filepath.Join(home, ".wkeep-cooperative-v1")
	sel, e := load(loc, a[0])
	if e != nil {
		return 3
	}
	p, anc, n, e := parents(sel.Root)
	if e != nil {
		return 3
	}
	defer closeFiles(anc)
	rt, e := mWinOpen(p, n, true, ntDirAccess)
	if e != nil {
		return 3
	}
	defer rt.file.Close()
	m, e := manager(rt.file, true)
	if e != nil {
		return 3
	}
	defer m.close()
	if m.authority != sel.Anchor {
		return 3
	}
	work, req := a[1], a[2]
	name := targetName(work)
	cwd := filepath.Join(sel.Root, "pool", name)
	var child, meta *os.File
	var identity, metadata observedChild
	acquire := func(first bool) bool {
		got, err := m.withFence(func(held) receipt {
			current, e := load(loc, a[0])
			if e != nil || current != sel {
				return hold("changed-selection")
			}
			rec, e := m.readIsolated()
			if e != nil || rec.Work[work] != req {
				return hold("wrong-request")
			}
			bound, ok := rec.Children[req]
			if !ok || bound.Intent.Request.WorkID != work {
				return hold("unbound")
			}
			ch, e := mWinOpen(m.pool.file, name, true, ntDirAccess)
			if e != nil {
				return hold("child")
			}
			keep := false
			defer func() {
				if !keep {
					ch.file.Close()
				}
			}()
			if ch.id != bound.Child || !winIsolatedACL(ch.file, m.owner) {
				return hold("foreign-child")
			}
			g, e := mWinOpen(ch.file, ".git", true, ntDirAccess)
			if e != nil {
				return hold("git-directory")
			}
			defer func() {
				if !keep {
					g.file.Close()
				}
			}()
			if !winIsolatedACL(g.file, m.owner) {
				return hold("owner")
			}
			rootProof, ok := fullWindowsChild(ch.file)
			if !ok {
				return hold("root-id")
			}
			gitProof, ok := fullWindowsChild(g.file)
			if !ok || gitProof == rootProof || gitProof.VolumeSerial != rootProof.VolumeSerial || !m.check() {
				return hold("git-id")
			}
			if first {
				child = ch.file
				meta = g.file
				identity = rootProof
				metadata = gitProof
				keep = true
			} else {
				one, ok := fullWindowsChild(child)
				if !ok || one != identity || rootProof != identity {
					return hold("different-child")
				}
				two, ok := fullWindowsChild(meta)
				if !ok || two != metadata || gitProof != metadata {
					return hold("different-metadata")
				}
			}
			return receipt{Status: "read"}
		})
		return err == nil && got.Status == "read"
	}
	if !acquire(true) {
		if child != nil {
			child.Close()
		}
		if meta != nil {
			meta.Close()
		}
		return 3
	}
	defer child.Close()
	defer meta.Close()
	if !safeWinGitTree(cwd) {
		return 3
	}
	emit := func(phase string) bool {
		return json.NewEncoder(out).Encode(gitProof{phase, identity, metadata}) == nil
	}
	if !emit("ready") {
		return 3
	}
	lines := make(chan []byte, 2)
	go func() {
		sc := bufio.NewScanner(in)
		sc.Buffer(make([]byte, 1024), 4096)
		for sc.Scan() {
			lines <- append([]byte(nil), sc.Bytes()...)
		}
		close(lines)
	}()
	next := func() []byte {
		select {
		case b := <-lines:
			return b
		case <-time.After(30 * time.Second):
			return nil
		}
	}
	var start gitStart
	if !decodeExact(next(), &start) || start.StartedAt <= 0 || !acquire(false) {
		return 3
	}
	cur, _ := syscall.GetCurrentProcess()
	var w, g syscall.Handle
	if syscall.DuplicateHandle(cur, syscall.Handle(child.Fd()), cur, &w, 0, true, syscall.DUPLICATE_SAME_ACCESS) != nil {
		return 3
	}
	defer syscall.CloseHandle(w)
	if syscall.DuplicateHandle(cur, syscall.Handle(meta.Fd()), cur, &g, 0, true, syscall.DUPLICATE_SAME_ACCESS) != nil {
		return 3
	}
	defer syscall.CloseHandle(g)
	exe, e := os.Executable()
	if e != nil {
		return 3
	}
	target, _ := json.Marshal(gitProof{"proved", identity, metadata})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "proof", strconv.FormatUint(uint64(w), 10), strconv.FormatUint(uint64(g), 10), string(target))
	cmd.Dir = cwd
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, AdditionalInheritedHandles: []syscall.Handle{w, g}}
	cmd.Env = []string{"SystemRoot=" + os.Getenv("SystemRoot")}
	b, e := cmd.Output()
	var got gitProof
	if e != nil || !decodeExact(b, &got) || got != (gitProof{"proved", identity, metadata}) || !acquire(false) || !emit("proved") {
		return 3
	}
	// Both native handles are held for the entire fixed read-only Git recipe
	// on the enclosing Runner. This input is solely a completion handshake.
	if string(next()) != "finish" || !acquire(false) || !safeWinGitTree(cwd) || !emit("finished") {
		return 3
	}
	return 0
}
func proofGitWindows(a []string, out io.Writer) int {
	if len(a) != 3 || !ordinaryWindowsToken() {
		return 3
	}
	hand := func(v string) *os.File {
		n, e := strconv.ParseUint(v, 10, 64)
		if e != nil || n == 0 {
			return nil
		}
		return os.NewFile(uintptr(n), "inherited-ntfs")
	}
	work, git := hand(a[0]), hand(a[1])
	if work == nil || git == nil {
		return 3
	}
	defer work.Close()
	defer git.Close()
	var expected gitProof
	if !decodeExact([]byte(a[2]), &expected) || expected.Phase != "proved" {
		return 3
	}
	x, ok := fullWindowsChild(work)
	if !ok || x != expected.Physical {
		return 3
	}
	y, ok := fullWindowsChild(git)
	if !ok || y != expected.Metadata {
		return 3
	}
	cwd, e := os.Getwd()
	if e != nil {
		return 3
	}
	p, anc, n, e := parents(cwd)
	if e != nil {
		return 3
	}
	defer closeFiles(anc)
	w, e := mWinOpen(p, n, true, ntDirAccess)
	if e != nil {
		return 3
	}
	defer w.file.Close()
	g, e := mWinOpen(w.file, ".git", true, ntDirAccess)
	if e != nil {
		return 3
	}
	defer g.file.Close()
	rootProof, ok := fullWindowsChild(w.file)
	if !ok || rootProof != x {
		return 3
	}
	gitProof, ok := fullWindowsChild(g.file)
	if !ok || gitProof != y {
		return 3
	}
	if json.NewEncoder(out).Encode(expected) != nil {
		return 3
	}
	return 0
}
func FixedGitWindows(a []string, in io.Reader, out io.Writer) int {
	if len(a) == 0 {
		return 3
	}
	switch a[0] {
	case "hold":
		return heldGitWindows(a[1:], in, out)
	case "proof":
		return proofGitWindows(a[1:], out)
	default:
		return 3
	}
}
