package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/local/mybox/internal/netutil"
)

const (
	// DefaultVersion is the fallback app version when running unbundled (e.g., go run / tests).
	DefaultVersion = "2.2.0"
	// ReleasesPageURL is the public GitHub Releases page for manual fallback download.
	ReleasesPageURL = "https://github.com/1518830942/mybox/releases"
	latestAPIURL    = "https://api.github.com/repos/1518830942/mybox/releases/latest"
)

// Status represents the lifecycle phase of the in-app updater.
type Status string

const (
	StatusIdle        Status = "idle"
	StatusChecking    Status = "checking"
	StatusUpToDate    Status = "up_to_date"
	StatusAvailable   Status = "available"
	StatusDownloading Status = "downloading"
	StatusInstalled   Status = "installed"
	StatusError       Status = "error"
)

// State is the UI-ready snapshot of in-app update status and download progress.
type State struct {
	Status          Status  `json:"status"`
	CurrentVersion  string  `json:"currentVersion"`
	LatestVersion   string  `json:"latestVersion,omitempty"`
	Notes           string  `json:"notes,omitempty"`
	ReleaseURL      string  `json:"releaseUrl"`
	Downloaded      int64   `json:"downloaded,omitempty"`
	Total           int64   `json:"total,omitempty"`
	Progress        float64 `json:"progress,omitempty"` // 0.0 .. 1.0
	AutoUpdateReady bool    `json:"autoUpdateReady"`
	RolledBackFrom  string  `json:"rolledBackFrom,omitempty"`
	Message         string  `json:"message,omitempty"`
	CheckedAt       int64   `json:"checkedAt,omitempty"`
}

// PendingUpdate abstracts a discovered update ready to be downloaded and installed.
type PendingUpdate interface {
	Version() string
	Notes() string
	Install(ctx context.Context, progress func(downloaded, total int64)) error
}

// Backend abstracts MyGo's native signed updater so unit tests remain fully deterministic.
type Backend interface {
	Enabled() bool
	CurrentVersion() string
	ConfirmStart()
	RolledBack() string
	Check(ctx context.Context) (PendingUpdate, error)
	Relaunch()
}

type mygoPendingUpdate struct {
	up *mygo.Update
}

func (p mygoPendingUpdate) Version() string { return p.up.Version }
func (p mygoPendingUpdate) Notes() string   { return p.up.Notes }
func (p mygoPendingUpdate) Install(ctx context.Context, progress func(downloaded, total int64)) error {
	return p.up.Install(ctx, progress)
}

// MyGoBackend delegates directly to MyGo's native signed & delta auto-updater.
type MyGoBackend struct{}

func NewMyGoBackend() MyGoBackend {
	// Route GitHub update checks and archive downloads through the system proxy when configured.
	mygo.Updater.SetHTTPClient(netutil.SystemProxyClient(0))
	return MyGoBackend{}
}

func (MyGoBackend) Enabled() bool { return mygo.Updater.Enabled() }

func (MyGoBackend) CurrentVersion() string {
	v := strings.TrimSpace(strings.TrimPrefix(mygo.App.Version(), "v"))
	if v == "" {
		return DefaultVersion
	}
	return v
}

func (MyGoBackend) ConfirmStart()      { mygo.Updater.ConfirmStart() }
func (MyGoBackend) RolledBack() string { return mygo.Updater.RolledBack() }

func (MyGoBackend) Check(ctx context.Context) (PendingUpdate, error) {
	up, err := mygo.Updater.Check(ctx)
	if err != nil {
		return nil, err
	}
	if up == nil {
		return nil, nil
	}
	return mygoPendingUpdate{up: up}, nil
}

func (MyGoBackend) Relaunch() { mygo.App.Relaunch() }

// Service coordinates in-app update checking, signed delta installation, and relaunch.
type Service struct {
	mu       sync.RWMutex
	backend  Backend
	httpCli  *http.Client
	state    State
	pending  PendingUpdate
	onChange func(State)
	openURL  func(string) error
}

// Options configures Updater Service creation.
type Options struct {
	Backend Backend
	HTTP    *http.Client
	OpenURL func(string) error
}

// New initializes the Updater service and records whether the current build supports one-click install.
func New(opts Options) *Service {
	backend := opts.Backend
	if backend == nil {
		backend = NewMyGoBackend()
	}
	httpCli := opts.HTTP
	if httpCli == nil {
		httpCli = netutil.SystemProxyClient(10 * time.Second)
	}
	openFn := opts.OpenURL
	if openFn == nil {
		openFn = openExternalURL
	}

	curVer := strings.TrimSpace(strings.TrimPrefix(backend.CurrentVersion(), "v"))
	if curVer == "" {
		curVer = DefaultVersion
	}

	return &Service{
		backend: backend,
		httpCli: httpCli,
		openURL: openFn,
		state: State{
			Status:          StatusIdle,
			CurrentVersion:  curVer,
			ReleaseURL:      ReleasesPageURL,
			AutoUpdateReady: backend.Enabled(),
		},
	}
}

// SetOnChange registers a callback fired whenever update state or download progress changes.
func (s *Service) SetOnChange(fn func(State)) {
	s.mu.Lock()
	s.onChange = fn
	s.mu.Unlock()
}

// ConfirmStart signals that the app started cleanly (prevents false rollback)
// and surfaces any rollback notice if a previous update failed to boot.
func (s *Service) ConfirmStart() {
	s.backend.ConfirmStart()
	rolled := strings.TrimSpace(s.backend.RolledBack())
	if rolled == "" {
		return
	}
	s.setState(func(st *State) {
		st.RolledBackFrom = rolled
		st.Message = fmt.Sprintf("检测到新版本 %s 启动异常，已自动回退到稳定版本 v%s", rolled, st.CurrentVersion)
	})
}

// State returns a snapshot of the current update status.
func (s *Service) State() State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state
}

// Check inspects whether a newer release is available.
// Uses MyGo's native signed updater when enabled; falls back to GitHub Releases API in dev/portable builds.
func (s *Service) Check(ctx context.Context) (State, error) {
	s.mu.Lock()
	if s.state.Status == StatusChecking || s.state.Status == StatusDownloading {
		st := s.state
		s.mu.Unlock()
		return st, nil
	}
	s.state.Status = StatusChecking
	s.state.Message = "正在检查最新版本…"
	s.state.AutoUpdateReady = s.backend.Enabled()
	cb := s.onChange
	st := s.state
	s.mu.Unlock()
	if cb != nil {
		cb(st)
	}

	if s.backend.Enabled() {
		up, err := s.backend.Check(ctx)
		if err != nil {
			s.setState(func(st *State) {
				st.Status = StatusError
				st.CheckedAt = time.Now().Unix()
				st.Message = "检查更新失败：" + friendlyUpdateError(err)
			})
			return s.State(), err
		}
		if up == nil {
			s.mu.Lock()
			s.pending = nil
			s.mu.Unlock()
			s.setState(func(st *State) {
				st.Status = StatusUpToDate
				st.LatestVersion = st.CurrentVersion
				st.Notes = ""
				st.CheckedAt = time.Now().Unix()
				st.Message = fmt.Sprintf("当前已是最新版本 v%s", st.CurrentVersion)
			})
			return s.State(), nil
		}
		s.mu.Lock()
		s.pending = up
		s.mu.Unlock()
		ver := strings.TrimPrefix(strings.TrimSpace(up.Version()), "v")
		s.setState(func(st *State) {
			st.Status = StatusAvailable
			st.LatestVersion = ver
			st.Notes = strings.TrimSpace(up.Notes())
			st.ReleaseURL = fmt.Sprintf("%s/tag/v%s", ReleasesPageURL, ver)
			st.CheckedAt = time.Now().Unix()
			st.Message = fmt.Sprintf("发现新版本 v%s，可一键更新安装", ver)
		})
		return s.State(), nil
	}

	// Fallback for unbundled dev / portable runs: query GitHub Releases latest tag read-only.
	latestVer, notes, htmlURL, err := s.checkGitHubFallback(ctx)
	if err != nil {
		s.setState(func(st *State) {
			st.Status = StatusError
			st.CheckedAt = time.Now().Unix()
			st.Message = "检查更新失败：" + friendlyUpdateError(err)
		})
		return s.State(), err
	}
	if compareSemver(latestVer, s.State().CurrentVersion) > 0 {
		s.setState(func(st *State) {
			st.Status = StatusAvailable
			st.LatestVersion = latestVer
			st.Notes = notes
			if htmlURL != "" {
				st.ReleaseURL = htmlURL
			}
			st.CheckedAt = time.Now().Unix()
			st.Message = fmt.Sprintf("发现新版本 v%s（当前为开发/便携模式，可前往发布页下载安装包）", latestVer)
		})
		return s.State(), nil
	}
	s.setState(func(st *State) {
		st.Status = StatusUpToDate
		st.LatestVersion = latestVer
		st.CheckedAt = time.Now().Unix()
		st.Message = fmt.Sprintf("当前已是最新版本 v%s", st.CurrentVersion)
	})
	return s.State(), nil
}

// CheckAsync triggers a background update check (safe for startup & UI button clicks).
func (s *Service) CheckAsync() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, _ = s.Check(ctx)
	}()
}

// Install downloads, verifies the cryptographic signature, and stages the pending update.
func (s *Service) Install(ctx context.Context) (State, error) {
	s.mu.Lock()
	if s.state.Status == StatusDownloading {
		st := s.state
		s.mu.Unlock()
		return st, nil
	}
	pending := s.pending
	if pending == nil {
		s.mu.Unlock()
		err := errors.New("当前没有可直接安装的更新，请先检查更新或前往发布页下载")
		return s.State(), err
	}
	s.state.Status = StatusDownloading
	s.state.Downloaded = 0
	s.state.Total = 0
	s.state.Progress = 0
	s.state.Message = fmt.Sprintf("正在下载并校验 v%s…", s.state.LatestVersion)
	cb := s.onChange
	st := s.state
	s.mu.Unlock()
	if cb != nil {
		cb(st)
	}

	var lastNotify time.Time
	err := pending.Install(ctx, func(downloaded, total int64) {
		now := time.Now()
		// Throttle progress signal updates to ~15 Hz so Native UI stays buttery smooth.
		if downloaded < total && !lastNotify.IsZero() && now.Sub(lastNotify) < 65*time.Millisecond {
			return
		}
		lastNotify = now
		var pct float64
		if total > 0 {
			pct = float64(downloaded) / float64(total)
			if pct > 1 {
				pct = 1
			}
		}
		s.setState(func(st *State) {
			st.Downloaded = downloaded
			st.Total = total
			st.Progress = pct
			if total > 0 {
				st.Message = fmt.Sprintf("正在下载 v%s（%.0f%%）…", st.LatestVersion, pct*100)
			} else {
				st.Message = fmt.Sprintf("正在下载 v%s…", st.LatestVersion)
			}
		})
	})
	if err != nil {
		s.setState(func(st *State) {
			st.Status = StatusError
			st.Message = "更新安装失败：" + friendlyUpdateError(err)
		})
		return s.State(), err
	}

	s.setState(func(st *State) {
		st.Status = StatusInstalled
		st.Progress = 1
		st.Message = fmt.Sprintf("v%s 已就绪，点击「立即重启」即可完成升级", st.LatestVersion)
	})
	return s.State(), nil
}

// InstallAsync downloads and installs the pending update in the background.
func (s *Service) InstallAsync() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		_, _ = s.Install(ctx)
	}()
}

// Relaunch restarts the application into the newly installed version.
func (s *Service) Relaunch() {
	s.backend.Relaunch()
}

// OpenReleasesPage opens the GitHub Releases page in the user's default browser.
func (s *Service) OpenReleasesPage() error {
	url := s.State().ReleaseURL
	if url == "" {
		url = ReleasesPageURL
	}
	return s.openURL(url)
}

func (s *Service) setState(mutate func(*State)) {
	s.mu.Lock()
	mutate(&s.state)
	st := s.state
	cb := s.onChange
	s.mu.Unlock()
	if cb != nil {
		cb(st)
	}
}

func (s *Service) checkGitHubFallback(ctx context.Context) (version, notes, htmlURL string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestAPIURL, nil)
	if err != nil {
		return "", "", "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "MyBox-Updater")

	resp, err := s.httpCli.Do(req)
	if err != nil {
		return "", "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return "", "", "", err
	}
	var rel struct {
		TagName string `json:"tag_name"`
		Body    string `json:"body"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.Unmarshal(body, &rel); err != nil {
		return "", "", "", err
	}
	ver := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	if ver == "" {
		return "", "", "", errors.New("未解析到最新版本号")
	}
	return ver, strings.TrimSpace(rel.Body), strings.TrimSpace(rel.HTMLURL), nil
}

// compareSemver compares two dot-separated versions ("2.2.0" vs "2.1.0"), returning -1, 0, or 1.
func compareSemver(a, b string) int {
	pa := parseSemverParts(a)
	pb := parseSemverParts(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			if pa[i] > pb[i] {
				return 1
			}
			return -1
		}
	}
	return 0
}

func parseSemverParts(v string) [3]int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if dash := strings.IndexByte(v, '-'); dash >= 0 {
		v = v[:dash]
	}
	parts := strings.Split(v, ".")
	var out [3]int
	for i := 0; i < len(parts) && i < 3; i++ {
		if n, err := strconv.Atoi(parts[i]); err == nil {
			out[i] = n
		}
	}
	return out
}

func friendlyUpdateError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, mygo.ErrUpdatesDisabled) {
		return "当前安装包未开启应用内更新，请前往发布页手动下载"
	}
	msg := err.Error()
	if strings.Contains(strings.ToLower(msg), "timeout") || strings.Contains(strings.ToLower(msg), "deadline") {
		return "连接更新服务器超时，请检查网络或代理后重试"
	}
	return msg
}

func openExternalURL(target string) error {
	if !strings.HasPrefix(target, "https://") && !strings.HasPrefix(target, "http://") {
		return errors.New("仅支持打开 http/https 链接")
	}
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", target).Start()
	case "windows":
		return exec.Command("cmd", "/c", "start", "", target).Start()
	default:
		return exec.Command("xdg-open", target).Start()
	}
}
