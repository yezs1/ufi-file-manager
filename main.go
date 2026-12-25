package main

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/hirochachacha/go-smb2"
)

//go:embed web/index.html web/desktop/windows-shortcut.cmd web/desktop/macos-shortcut.zip
var embedded embed.FS

var (
	errBadPath     = errors.New("invalid path")
	errNotDir      = errors.New("not a directory")
	errUnsupported = errors.New("unsupported file type")
)

type app struct {
	smbAddr string
	share   string
	base    string
}

type smbHandle struct {
	conn net.Conn
	sess *smb2.Session
	fs   *smb2.Share
}

func (a *app) remote(rel string) string {
	if rel == "" {
		return a.base
	}
	return a.base + "/" + rel
}

func (a *app) connect() (*smbHandle, error) {
	conn, err := net.DialTimeout("tcp", a.smbAddr, 5*time.Second)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	d := &smb2.Dialer{Initiator: &smb2.NTLMInitiator{User: "guest", Password: ""}}
	sess, err := d.Dial(conn)
	if err != nil {
		conn.Close()
		return nil, err
	}
	h := &smbHandle{conn: conn, sess: sess}
	sh, err := sess.Mount(a.share)
	if err != nil {
		_ = sess.Logoff()
		conn.Close()
		return nil, err
	}
	h.fs = sh
	_ = conn.SetDeadline(time.Time{})
	return h, nil
}

func (h *smbHandle) close() {
	if h.fs != nil {
		_ = h.fs.Umount()
	}
	if h.sess != nil {
		_ = h.sess.Logoff()
	}
	_ = h.conn.Close()
}

func validSegment(s string) bool {
	if s == "" || s == "." || s == ".." || len(s) > 255 || !utf8.ValidString(s) || strings.ContainsAny(s, "/\\") {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func cleanRel(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if len(raw) > 2048 || !utf8.ValidString(raw) {
		return "", errBadPath
	}
	for _, part := range strings.Split(raw, "/") {
		if !validSegment(part) {
			return "", errBadPath
		}
	}
	return raw, nil
}

func joinRel(dir, name string) string {
	if dir == "" {
		return name
	}
	return dir + "/" + name
}

func parentOf(rel string) string {
	p := path.Dir(rel)
	if p == "." {
		return ""
	}
	return p
}

// checkPath walks every component with Lstat, so no operation follows a symbolic link.
func (a *app) checkPath(sh *smb2.Share, rel string) error {
	root, err := sh.Lstat(a.base)
	if err != nil {
		return err
	}
	if root.Mode()&os.ModeSymlink != 0 || !root.IsDir() {
		return errUnsupported
	}
	if rel == "" {
		return nil
	}
	cur := ""
	for _, part := range strings.Split(rel, "/") {
		cur = joinRel(cur, part)
		info, err := sh.Lstat(a.remote(cur))
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errUnsupported
		}
		if cur != rel && !info.IsDir() {
			return errNotDir
		}
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func fail(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"ok": false, "error": msg})
}

func storageError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errBadPath):
		fail(w, 400, "路径不合法")
	case errors.Is(err, errNotDir):
		fail(w, 400, "路径中有同名文件，不能作为文件夹访问")
	case errors.Is(err, errUnsupported):
		fail(w, 400, "不支持访问符号链接或特殊文件")
	case os.IsNotExist(err):
		fail(w, 404, "文件或文件夹不存在，可能已被其他设备移动或删除")
	case os.IsExist(err):
		fail(w, 409, "同名文件或文件夹已存在")
	case os.IsPermission(err):
		fail(w, 403, "共享存储拒绝了这项操作")
	default:
		log.Printf("storage operation failed: %v", err)
		fail(w, 500, "读写共享存储失败，请稍后重试")
	}
}

func connectFor(w http.ResponseWriter, a *app) (*smbHandle, bool) {
	h, err := a.connect()
	if err != nil {
		log.Printf("SMB connection failed: %v", err)
		fail(w, 503, "暂时无法连接原厂文件共享，请确认文件共享仍在运行")
		return nil, false
	}
	return h, true
}

func writeGuard(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("X-UFI-File") != "1" {
		fail(w, 403, "请求来源未通过校验，请刷新页面后重试")
		return false
	}
	return true
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	return json.NewDecoder(r.Body).Decode(dst)
}

func kindOf(info os.FileInfo) string {
	m := info.Mode()
	if m&os.ModeSymlink != 0 {
		return "link"
	}
	if info.IsDir() {
		return "dir"
	}
	if m.IsRegular() {
		return "file"
	}
	return "other"
}

func (a *app) handleShortcut(asset, downloadName, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		data, err := embedded.ReadFile(asset)
		if err != nil {
			http.Error(w, "shortcut unavailable", http.StatusInternalServerError)
			return
		}
		disposition := mime.FormatMediaType("attachment", map[string]string{"filename": downloadName})
		if disposition == "" {
			disposition = "attachment"
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Disposition", disposition)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(data)
	}
}

func (a *app) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" && r.URL.Path != "/index.html" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	page, err := embedded.ReadFile("web/index.html")
	if err != nil {
		http.Error(w, "page unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	_, _ = w.Write(page)
}

func (a *app) handleList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		fail(w, 405, "不支持的请求方式")
		return
	}
	rel, err := cleanRel(r.URL.Query().Get("path"))
	if err != nil {
		storageError(w, err)
		return
	}
	h, ok := connectFor(w, a)
	if !ok {
		return
	}
	defer h.close()
	if err := a.checkPath(h.fs, rel); err != nil {
		storageError(w, err)
		return
	}
	target := a.remote(rel)
	info, err := h.fs.Lstat(target)
	if err != nil {
		storageError(w, err)
		return
	}
	if !info.IsDir() {
		fail(w, 400, "这个路径不是文件夹")
		return
	}
	infos, err := h.fs.ReadDir(target)
	if err != nil {
		storageError(w, err)
		return
	}
	sort.SliceStable(infos, func(i, j int) bool {
		di, dj := infos[i].IsDir(), infos[j].IsDir()
		if di != dj {
			return di
		}
		ni, nj := strings.ToLower(infos[i].Name()), strings.ToLower(infos[j].Name())
		if ni == nj {
			return infos[i].Name() < infos[j].Name()
		}
		return ni < nj
	})
	entries := make([]map[string]any, 0, len(infos))
	for _, fi := range infos {
		var modified int64
		if !fi.ModTime().IsZero() {
			modified = fi.ModTime().UnixMilli()
		}
		entries = append(entries, map[string]any{
			"name": fi.Name(), "kind": kindOf(fi), "size": fi.Size(), "modTime": modified,
		})
	}
	resp := map[string]any{"ok": true, "path": rel, "entries": entries}
	if st, err := h.fs.Statfs(a.base); err == nil {
		resp["free"] = st.AvailableBlockCount() * st.BlockSize()
		resp["total"] = st.TotalBlockCount() * st.BlockSize()
	}
	writeJSON(w, 200, resp)
}

func (a *app) handleDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		fail(w, 405, "不支持的请求方式")
		return
	}
	rel, err := cleanRel(r.URL.Query().Get("path"))
	if err != nil || rel == "" {
		fail(w, 400, "请选择要下载的文件")
		return
	}
	h, ok := connectFor(w, a)
	if !ok {
		return
	}
	defer h.close()
	if err := a.checkPath(h.fs, rel); err != nil {
		storageError(w, err)
		return
	}
	remote := a.remote(rel)
	info, err := h.fs.Lstat(remote)
	if err != nil {
		storageError(w, err)
		return
	}
	if !info.Mode().IsRegular() {
		fail(w, 400, "只能下载普通文件，不能直接下载文件夹")
		return
	}
	f, err := h.fs.Open(remote)
	if err != nil {
		storageError(w, err)
		return
	}
	defer f.Close()
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": info.Name()})
	if disposition == "" {
		disposition = "attachment"
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

func suffix() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func (a *app) handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		w.Header().Set("Allow", "PUT")
		fail(w, 405, "不支持的请求方式")
		return
	}
	if !writeGuard(w, r) {
		return
	}
	rel, err := cleanRel(r.URL.Query().Get("path"))
	if err != nil || rel == "" {
		fail(w, 400, "文件名或路径不合法")
		return
	}
	overwrite := r.URL.Query().Get("overwrite") == "1"
	parent := parentOf(rel)
	h, ok := connectFor(w, a)
	if !ok {
		return
	}
	defer h.close()
	if err := a.checkPath(h.fs, parent); err != nil {
		storageError(w, err)
		return
	}
	pinfo, err := h.fs.Lstat(a.remote(parent))
	if err != nil {
		storageError(w, err)
		return
	}
	if !pinfo.IsDir() {
		fail(w, 400, "目标位置不是文件夹")
		return
	}
	dest := a.remote(rel)
	info, statErr := h.fs.Lstat(dest)
	if statErr != nil && !os.IsNotExist(statErr) {
		storageError(w, statErr)
		return
	}
	exists := statErr == nil
	if exists {
		if info.IsDir() {
			fail(w, 409, "同名文件夹已存在，不能覆盖")
			return
		}
		if !info.Mode().IsRegular() {
			fail(w, 400, "同名位置不是普通文件，不能覆盖")
			return
		}
		if !overwrite {
			fail(w, 409, "同名文件已存在")
			return
		}
	}
	if !exists {
		f, err := h.fs.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0666)
		if err != nil {
			if os.IsExist(err) {
				fail(w, 409, "同名文件已存在")
			} else {
				storageError(w, err)
			}
			return
		}
		n, copyErr := io.Copy(f, r.Body)
		closeErr := f.Close()
		if copyErr != nil || closeErr != nil {
			_ = h.fs.Remove(dest)
			if copyErr != nil {
				log.Printf("upload interrupted: %v", copyErr)
			} else {
				log.Printf("upload close failed: %v", closeErr)
			}
			fail(w, 500, "上传中断，未完成的文件已清理")
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "size": n})
		return
	}
	// Overwrite through a temporary file and a backup, so a failed transfer never truncates the old file.
	tmpRel := joinRel(parent, ".ufi-upload-"+suffix()+".tmp")
	tmp := a.remote(tmpRel)
	f, err := h.fs.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0666)
	if err != nil {
		storageError(w, err)
		return
	}
	n, copyErr := io.Copy(f, r.Body)
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil {
		_ = h.fs.Remove(tmp)
		if copyErr != nil {
			log.Printf("replacement upload interrupted: %v", copyErr)
		} else {
			log.Printf("replacement upload close failed: %v", closeErr)
		}
		fail(w, 500, "上传中断，原文件未改动")
		return
	}
	backupRel := joinRel(parent, ".ufi-backup-"+suffix()+".tmp")
	backup := a.remote(backupRel)
	if err := h.fs.Rename(dest, backup); err != nil {
		_ = h.fs.Remove(tmp)
		log.Printf("cannot move old file aside: %v", err)
		fail(w, 500, "无法替换原文件，原文件未改动")
		return
	}
	if err := h.fs.Rename(tmp, dest); err != nil {
		log.Printf("cannot install replacement: %v", err)
		restoreErr := h.fs.Rename(backup, dest)
		_ = h.fs.Remove(tmp)
		if restoreErr != nil {
			log.Printf("cannot restore old file: %v", restoreErr)
			fail(w, 500, "替换失败，旧文件暂存为 "+backupRel)
		} else {
			fail(w, 500, "替换文件失败，原文件已恢复")
		}
		return
	}
	if err := h.fs.Remove(backup); err != nil {
		log.Printf("warning: replacement succeeded but backup cleanup failed: %v", err)
	}
	writeJSON(w, 200, map[string]any{"ok": true, "size": n})
}

func (a *app) handleMkdir(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		fail(w, 405, "不支持的请求方式")
		return
	}
	if !writeGuard(w, r) {
		return
	}
	var req struct{ Path, Name string }
	if err := readJSON(w, r, &req); err != nil {
		fail(w, 400, "请求内容不合法")
		return
	}
	parent, err := cleanRel(req.Path)
	if err != nil {
		fail(w, 400, "路径不合法")
		return
	}
	if !validSegment(req.Name) || strings.TrimSpace(req.Name) == "" {
		fail(w, 400, "文件夹名称为空或包含不允许的字符")
		return
	}
	rel := joinRel(parent, req.Name)
	h, ok := connectFor(w, a)
	if !ok {
		return
	}
	defer h.close()
	if err := a.checkPath(h.fs, parent); err != nil {
		storageError(w, err)
		return
	}
	dest := a.remote(rel)
	if _, err := h.fs.Lstat(dest); err == nil {
		fail(w, 409, "同名文件或文件夹已存在")
		return
	} else if !os.IsNotExist(err) {
		storageError(w, err)
		return
	}
	if err := h.fs.Mkdir(dest, 0755); err != nil {
		storageError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "path": rel})
}

func (a *app) handleRename(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		fail(w, 405, "不支持的请求方式")
		return
	}
	if !writeGuard(w, r) {
		return
	}
	var req struct{ Path, NewName string }
	if err := readJSON(w, r, &req); err != nil {
		fail(w, 400, "请求内容不合法")
		return
	}
	rel, err := cleanRel(req.Path)
	if err != nil || rel == "" {
		fail(w, 400, "要重命名的路径不合法")
		return
	}
	if !validSegment(req.NewName) || strings.TrimSpace(req.NewName) == "" {
		fail(w, 400, "新名称为空或包含不允许的字符")
		return
	}
	h, ok := connectFor(w, a)
	if !ok {
		return
	}
	defer h.close()
	if err := a.checkPath(h.fs, rel); err != nil {
		storageError(w, err)
		return
	}
	if _, err := h.fs.Lstat(a.remote(rel)); err != nil {
		storageError(w, err)
		return
	}
	parent := parentOf(rel)
	oldName := path.Base(rel)
	if oldName == req.NewName {
		writeJSON(w, 200, map[string]any{"ok": true, "path": rel})
		return
	}
	destRel := joinRel(parent, req.NewName)
	dest := a.remote(destRel)
	if _, err := h.fs.Lstat(dest); err == nil {
		fail(w, 409, "目标名称已存在，请换一个名称")
		return
	} else if !os.IsNotExist(err) {
		storageError(w, err)
		return
	}
	if err := h.fs.Rename(a.remote(rel), dest); err != nil {
		storageError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "path": destRel})
}

func removeTree(sh *smb2.Share, remote string) error {
	info, err := sh.Lstat(remote)
	if err != nil {
		return err
	}
	if info.IsDir() {
		children, err := sh.ReadDir(remote)
		if err != nil {
			return err
		}
		for _, child := range children {
			if err := removeTree(sh, remote+"/"+child.Name()); err != nil {
				return err
			}
		}
	}
	return sh.Remove(remote)
}

func (a *app) handleDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		fail(w, 405, "不支持的请求方式")
		return
	}
	if !writeGuard(w, r) {
		return
	}
	var req struct{ Path string }
	if err := readJSON(w, r, &req); err != nil {
		fail(w, 400, "请求内容不合法")
		return
	}
	rel, err := cleanRel(req.Path)
	if err != nil || rel == "" {
		fail(w, 400, "不能删除共享根目录，请选择要删除的文件或文件夹")
		return
	}
	h, ok := connectFor(w, a)
	if !ok {
		return
	}
	defer h.close()
	if err := a.checkPath(h.fs, rel); err != nil {
		storageError(w, err)
		return
	}
	if _, err := h.fs.Lstat(a.remote(rel)); err != nil {
		storageError(w, err)
		return
	}
	if err := removeTree(h.fs, a.remote(rel)); err != nil {
		log.Printf("delete failed: %v", err)
		if os.IsPermission(err) {
			fail(w, 403, "删除中断：共享存储拒绝删除其中某些内容")
		} else if os.IsNotExist(err) {
			fail(w, 409, "删除过程中有内容被其他操作改动，请刷新列表确认")
		} else {
			fail(w, 500, "删除未完成，部分内容可能已被删除，请刷新列表确认")
		}
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func main() {
	addr := flag.String("addr", "0.0.0.0:8687", "HTTP listen address")
	smbAddr := flag.String("smb", "127.0.0.1:445", "Samba server address")
	share := flag.String("share", "F50 Pro", "Samba share name")
	base := flag.String("base", "机内存储", "Folder inside the share exposed by the file manager")
	flag.Parse()
	a := &app{smbAddr: *smbAddr, share: *share, base: strings.Trim(*base, "/")}
	if a.base == "" || strings.Contains(a.base, "\\") {
		log.Fatal("invalid --base folder")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", a.handleIndex)
	mux.HandleFunc("/api/list", a.handleList)
	mux.HandleFunc("/api/download", a.handleDownload)
	mux.HandleFunc("/api/upload", a.handleUpload)
	mux.HandleFunc("/api/mkdir", a.handleMkdir)
	mux.HandleFunc("/api/rename", a.handleRename)
	mux.HandleFunc("/api/delete", a.handleDelete)
	mux.HandleFunc("/shortcuts/windows", a.handleShortcut("web/desktop/windows-shortcut.cmd", "F50 Pro 机内存储 - Windows快捷方式.cmd", "application/octet-stream"))
	mux.HandleFunc("/shortcuts/macos", a.handleShortcut("web/desktop/macos-shortcut.zip", "F50 Pro 机内存储 - 苹果电脑快捷方式.zip", "application/zip"))
	srv := &http.Server{Addr: *addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second, MaxHeaderBytes: 64 << 10}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		_ = srv.Close()
	}()
	log.Printf("UFI file manager listening on %s, share %q, folder %q", *addr, a.share, a.base)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
