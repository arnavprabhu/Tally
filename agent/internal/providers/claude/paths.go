package claude

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// getenv is swappable in tests.
var getenv = os.Getenv

// configDirs returns the Claude config roots from CLAUDE_CONFIG_DIR (comma separated, like
// ccusage) plus the provider option "config_dirs". Relative or empty entries are ignored.
func configDirs(home string, opts map[string]string) []string {
	var out []string
	for _, raw := range []string{getenv("CLAUDE_CONFIG_DIR"), opts["config_dirs"]} {
		for _, p := range strings.Split(raw, ",") {
			p = strings.TrimSpace(p)
			if strings.HasPrefix(p, "~/") {
				p = filepath.Join(home, p[2:])
			}
			if p == "" || !filepath.IsAbs(p) {
				continue
			}
			out = append(out, filepath.Clean(p))
		}
	}
	return out
}

// projectRoots lists every directory (or single .jsonl file) that can hold Claude Code
// transcripts, mirroring CodexBar's ClaudeConfigPaths.costProjectsRoots:
//   - ~/.config/claude/projects, ~/.claude/projects
//   - $CLAUDE_CONFIG_DIR/projects (each entry)
//   - Claude Desktop agent/code sessions: ~/Library/Application Support/Claude/{local-agent-mode-sessions,
//     claude-code-sessions}/**/.claude/projects and their audit.jsonl files (depth ≤ 4)
//   - claude-swap profile slots: ~/.claude-swap-backup/sessions/<n>-*/projects (+ XDG on Linux)
//
// Unlike CodexBar, the default roots are always included even when CLAUDE_CONFIG_DIR is set:
// the daemon (launchd/systemd) usually doesn't inherit the shell env, and the uploaded hour
// buckets are absolute totals, so the root set must not depend on how tally was started.
func projectRoots(home, goos string, opts map[string]string) []string {
	roots := []string{
		filepath.Join(home, ".config", "claude", "projects"),
		filepath.Join(home, ".claude", "projects"),
	}
	for _, d := range configDirs(home, opts) {
		roots = append(roots, filepath.Join(d, "projects"))
	}
	roots = append(roots, desktopRoots(home)...)

	swapRoots := []string{filepath.Join(home, ".claude-swap-backup", "sessions")}
	if goos == "linux" {
		xdg := getenv("XDG_DATA_HOME")
		if !strings.HasPrefix(xdg, "/") {
			xdg = filepath.Join(home, ".local", "share")
		}
		swapRoots = append(swapRoots, filepath.Join(xdg, "claude-swap", "sessions"))
	}
	for _, sr := range swapRoots {
		entries, err := os.ReadDir(sr)
		if err != nil {
			continue
		}
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		sort.Strings(names)
		for _, n := range names {
			if strings.HasPrefix(n, ".") {
				continue
			}
			parts := strings.SplitN(n, "-", 2)
			if len(parts) != 2 {
				continue
			}
			if num, err := strconv.Atoi(parts[0]); err != nil || num <= 0 {
				continue
			}
			p := filepath.Join(sr, n, "projects")
			if fi, err := os.Stat(p); err == nil && fi.IsDir() {
				roots = append(roots, p)
			}
		}
	}

	// Dedupe by resolved path; keep only existing ones.
	seen := map[string]bool{}
	out := roots[:0:0]
	for _, r := range roots {
		if _, err := os.Stat(r); err != nil {
			continue
		}
		key := r
		if res, err := filepath.EvalSymlinks(r); err == nil {
			key = res
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, r)
	}
	return out
}

var desktopSkipDirs = map[string]bool{
	".build": true, ".git": true, "build": true, "DerivedData": true,
	"node_modules": true, "outputs": true, "target": true,
}

// desktopRoots mirrors ClaudeDesktopProjectsLocator (BFS, depth ≤ 4, no symlinks).
func desktopRoots(home string) []string {
	base := filepath.Join(home, "Library", "Application Support", "Claude")
	type item struct {
		path  string
		depth int
	}
	var queue []item
	for _, n := range []string{"local-agent-mode-sessions", "claude-code-sessions"} {
		queue = append(queue, item{filepath.Join(base, n), 0})
	}
	var roots []string
	visited := map[string]bool{}
	for i := 0; i < len(queue) && i < 20000; i++ {
		cur := queue[i]
		proj := filepath.Join(cur.path, ".claude", "projects")
		if fi, err := os.Stat(proj); err == nil && fi.IsDir() {
			roots = append(roots, proj)
		}
		audit := filepath.Join(cur.path, "audit.jsonl")
		if fi, err := os.Lstat(audit); err == nil && fi.Mode().IsRegular() {
			roots = append(roots, audit)
		}
		if cur.depth >= 4 {
			continue
		}
		entries, err := os.ReadDir(cur.path)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || e.Type()&os.ModeSymlink != 0 || desktopSkipDirs[e.Name()] {
				continue
			}
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			p := filepath.Join(cur.path, e.Name())
			if visited[p] {
				continue
			}
			visited[p] = true
			queue = append(queue, item{p, cur.depth + 1})
		}
	}
	return roots
}

// listJSONL walks the roots and returns every non-empty *.jsonl file (hidden dirs skipped),
// with its modification time.
func listJSONL(roots []string) []fileInfo {
	seen := map[string]bool{}
	var files []fileInfo
	for _, root := range roots {
		fi, err := os.Stat(root)
		if err != nil {
			continue
		}
		if !fi.IsDir() {
			if strings.HasSuffix(strings.ToLower(root), ".jsonl") && fi.Size() > 0 && !seen[root] {
				seen[root] = true
				files = append(files, fileInfo{path: root, size: fi.Size(), mtime: fi.ModTime().Unix()})
			}
			continue
		}
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				if p != root && strings.HasPrefix(name, ".") {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasPrefix(name, ".") || !strings.HasSuffix(strings.ToLower(name), ".jsonl") {
				return nil
			}
			info, err := d.Info()
			if err != nil || info.Size() == 0 || !info.Mode().IsRegular() || seen[p] {
				return nil
			}
			seen[p] = true
			files = append(files, fileInfo{path: p, size: info.Size(), mtime: info.ModTime().Unix()})
			return nil
		})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].path < files[j].path })
	return files
}

type fileInfo struct {
	path  string
	size  int64
	mtime int64
}

// projectDirName returns the encoded project directory for a transcript path: the path
// component right after the last "projects" component ("" if none).
func projectDirName(path string) string {
	parts := strings.Split(filepath.ToSlash(path), "/")
	for i := len(parts) - 2; i >= 0; i-- {
		if parts[i] == "projects" && i+1 < len(parts)-1 {
			return parts[i+1]
		}
	}
	return ""
}

// encodeProjectPath reproduces Claude Code's project directory naming: every
// non-alphanumeric character becomes '-'.
func encodeProjectPath(p string) string {
	var b strings.Builder
	for _, r := range p {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return b.String()
}

// decodeProjectDir is the lossy fallback when neither the transcript nor ~/.claude.json
// tells us the cwd: take the last '-'-separated segment.
func decodeProjectDir(dir string, known map[string]string) string {
	if dir == "" {
		return ""
	}
	if name, ok := known[dir]; ok {
		return name
	}
	trimmed := strings.Trim(dir, "-")
	if i := strings.LastIndex(trimmed, "-"); i >= 0 {
		return trimmed[i+1:]
	}
	return trimmed
}
