package vault

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/local/mybox/internal/pinyin"
	"github.com/local/mybox/internal/store"
)

// VaultProject represents a bound real folder organized under Department / Project.
type VaultProject struct {
	ID           string `json:"id"`
	Department   string `json:"department"`
	Project      string `json:"project"`
	DirPath      string `json:"dirPath"`
	DocCount     int    `json:"docCount"`
	VersionCount int    `json:"versionCount"`
	CreatedAt    int64  `json:"createdAt"`
}

// VaultVersion represents one real flat versioned file on disk.
type VaultVersion struct {
	ID           string `json:"id"`
	DocID        string `json:"docId"`
	VersionLabel string `json:"versionLabel"`
	FileName     string `json:"fileName"`
	FilePath     string `json:"filePath"`
	Note         string `json:"note"`
	FileSize     int64  `json:"fileSize"`
	CreatedAt    int64  `json:"createdAt"`
	IsActive     bool   `json:"isActive"`
	Exists       bool   `json:"exists"`
}

// VaultDoc groups multiple flat version files (e.g. 方案_v1.0.docx, 方案_v2.0.docx)
// under one logical document with an indexed active version pointer.
type VaultDoc struct {
	ID              string         `json:"id"`
	ProjectID       string         `json:"projectId"`
	Department      string         `json:"department"`
	Project         string         `json:"project"`
	DirPath         string         `json:"dirPath"`
	DocName         string         `json:"docName"`
	Ext             string         `json:"ext"`
	ActiveVersionID string         `json:"activeVersionId"`
	UpdatedAt       int64          `json:"updatedAt"`
	Versions        []VaultVersion `json:"versions"`
}

// FileInRequest describes filing a real disk file into a department/project folder.
type FileInRequest struct {
	SourcePath   string `json:"sourcePath"`
	ProjectID    string `json:"projectId"`
	DocName      string `json:"docName"`
	VersionLabel string `json:"versionLabel"`
	Mode         string `json:"mode"` // "copy" (default) | "move"
	Note         string `json:"note"`
}

// VersionSuggestion proposes clean docName and next version labels for a source file.
type VersionSuggestion struct {
	DocName          string   `json:"docName"`
	Ext              string   `json:"ext"`
	SuggestedMajor   string   `json:"suggestedMajor"`
	SuggestedMinor   string   `json:"suggestedMinor"`
	ExistingVersions []string `json:"existingVersions"`
}

// SyncReport summarizes reconciliation between real disk files and SQLite index.
type SyncReport struct {
	ProjectID   string `json:"projectId"`
	Added       int    `json:"added"`
	Missing     int    `json:"missing"`
	TotalActive int    `json:"totalActive"`
}

// Service manages department/project flat-versioned file organization.
type Service struct {
	mu           sync.Mutex
	store        *store.Store
	onOpenAction func()
}

var (
	versionStemRe = regexp.MustCompile(`^(.+?)[_\-\s][vV](\d+(?:\.\d+)*)$`)
	unsafeCharRe  = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)
)

// New creates a VaultService backed by SQLite.
func New(st *store.Store) *Service {
	return &Service{store: st}
}

// SetOnOpenAction registers an optional hook called before opening a file.
func (s *Service) SetOnOpenAction(fn func()) {
	s.mu.Lock()
	s.onOpenAction = fn
	s.mu.Unlock()
}

// ScanBaseDir discovers existing "<baseDir>/<部门>/<项目>" two-level folders,
// binds them cleanly, and indexes existing real files inside each project.
func (s *Service) ScanBaseDir(baseDir string) ([]VaultProject, error) {
	cleaned, err := normalizeDir(baseDir)
	if err != nil {
		return nil, err
	}
	deptEntries, err := os.ReadDir(cleaned)
	if err != nil {
		return nil, fmt.Errorf("读取目录失败：%w", err)
	}

	discovered := make([]VaultProject, 0)
	for _, de := range deptEntries {
		if !de.IsDir() || strings.HasPrefix(de.Name(), ".") {
			continue
		}
		deptName := de.Name()
		deptPath := filepath.Join(cleaned, deptName)
		projEntries, err := os.ReadDir(deptPath)
		if err != nil {
			continue
		}
		for _, pe := range projEntries {
			if !pe.IsDir() || strings.HasPrefix(pe.Name(), ".") {
				continue
			}
			projPath := filepath.Join(deptPath, pe.Name())
			p, err := s.AddProject(deptName, pe.Name(), projPath)
			if err != nil {
				continue
			}
			discovered = append(discovered, p)
		}
	}
	if len(discovered) == 0 {
		return nil, errors.New("未在所选目录下发现「部门/项目」两级子文件夹，可使用下方「单独绑定项目目录」手动添加")
	}
	return s.ListProjects()
}

// AddProject binds an existing (or newly created) directory as a department/project vault.
func (s *Service) AddProject(department, project, dirPath string) (VaultProject, error) {
	dept := strings.TrimSpace(department)
	proj := strings.TrimSpace(project)
	if dept == "" || proj == "" {
		return VaultProject{}, errors.New("部门名称与项目名称均不能为空")
	}
	cleaned, err := normalizeDir(dirPath)
	if err != nil {
		return VaultProject{}, err
	}

	s.mu.Lock()
	var existingID string
	err = s.store.DB().QueryRow(`SELECT id FROM vault_projects WHERE dir_path = ?`, cleaned).Scan(&existingID)
	if err == nil {
		// Update department/project display labels if re-bound.
		_, _ = s.store.DB().Exec(`UPDATE vault_projects SET department = ?, project = ? WHERE id = ?`, dept, proj, existingID)
		s.mu.Unlock()
		_, _ = s.SyncProject(existingID)
		return s.getProject(existingID)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		s.mu.Unlock()
		return VaultProject{}, err
	}

	id := newID("prj")
	now := time.Now().Unix()
	if _, err := s.store.DB().Exec(`
INSERT INTO vault_projects(id, department, project, dir_path, created_at)
VALUES (?, ?, ?, ?, ?)`, id, dept, proj, cleaned, now); err != nil {
		s.mu.Unlock()
		return VaultProject{}, err
	}
	s.mu.Unlock()

	_, _ = s.SyncProject(id)
	return s.getProject(id)
}

// RemoveProject removes the project binding from SQLite without deleting any real disk files.
func (s *Service) RemoveProject(projectID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.store.DB().Exec(`DELETE FROM vault_projects WHERE id = ?`, projectID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("未找到指定项目")
	}
	return nil
}

// ListProjects returns all bound department/project vaults with summary counts.
func (s *Service) ListProjects() ([]VaultProject, error) {
	rows, err := s.store.ReadDB().Query(`
SELECT p.id, p.department, p.project, p.dir_path, p.created_at,
       (SELECT COUNT(1) FROM vault_docs d WHERE d.project_id = p.id) AS doc_cnt,
       (SELECT COUNT(1) FROM vault_versions v JOIN vault_docs d ON v.doc_id = d.id WHERE d.project_id = p.id) AS ver_cnt
FROM vault_projects p
ORDER BY p.department ASC, p.project ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]VaultProject, 0)
	for rows.Next() {
		var p VaultProject
		if err := rows.Scan(&p.ID, &p.Department, &p.Project, &p.DirPath, &p.CreatedAt, &p.DocCount, &p.VersionCount); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SyncProject reconciles real flat files inside project.DirPath with the SQLite version index.
func (s *Service) SyncProject(projectID string) (SyncReport, error) {
	proj, err := s.getProject(projectID)
	if err != nil {
		return SyncReport{}, err
	}
	entries, err := os.ReadDir(proj.DirPath)
	if err != nil {
		return SyncReport{}, fmt.Errorf("无法读取项目目录 %s：%w", proj.DirPath, err)
	}

	report := SyncReport{ProjectID: projectID}
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") || strings.HasPrefix(e.Name(), "~$") {
			continue
		}
		fullPath := filepath.Join(proj.DirPath, e.Name())
		fi, err := e.Info()
		if err != nil {
			continue
		}
		var verID string
		err = s.store.DB().QueryRow(`SELECT id FROM vault_versions WHERE file_path = ?`, fullPath).Scan(&verID)
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return report, err
		}

		docName, verLabel, ext := parseFlatFilename(e.Name())
		docID, err := s.ensureDocLocked(projectID, docName, ext, fi.ModTime().Unix())
		if err != nil {
			return report, err
		}
		newVerID := newID("ver")
		if _, err := s.store.DB().Exec(`
INSERT INTO vault_versions(id, doc_id, version_label, file_path, note, file_size, created_at)
VALUES (?, ?, ?, ?, '', ?, ?)`,
			newVerID, docID, verLabel, fullPath, fi.Size(), fi.ModTime().Unix()); err != nil {
			return report, err
		}
		// If the doc has no active version yet, set this newly discovered file active.
		_, _ = s.store.DB().Exec(`
UPDATE vault_docs SET active_version_id = ?, updated_at = ?
WHERE id = ? AND active_version_id = ''`, newVerID, fi.ModTime().Unix(), docID)
		report.Added++
	}

	// Count missing vs existing tracked versions.
	rows, err := s.store.DB().Query(`
SELECT v.file_path FROM vault_versions v
JOIN vault_docs d ON v.doc_id = d.id
WHERE d.project_id = ?`, projectID)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var fp string
			if err := rows.Scan(&fp); err == nil {
				if _, statErr := os.Stat(fp); statErr != nil {
					report.Missing++
				} else {
					report.TotalActive++
				}
			}
		}
	}
	return report, nil
}

// SuggestVersion parses sourcePath and computes clean docName + next version suggestions
// (e.g. 1.0 -> 2.0 / 1.1) inside projectID.
func (s *Service) SuggestVersion(projectID, sourcePath string) (VersionSuggestion, error) {
	cleanedSrc := strings.TrimSpace(sourcePath)
	if cleanedSrc == "" {
		return VersionSuggestion{}, errors.New("请先选择或输入源文件路径")
	}
	base := filepath.Base(cleanedSrc)
	docName, _, ext := parseFlatFilename(base)

	out := VersionSuggestion{
		DocName:        docName,
		Ext:            ext,
		SuggestedMajor: "1.0",
		SuggestedMinor: "1.0",
	}
	if projectID == "" {
		return out, nil
	}

	rows, err := s.store.DB().Query(`
SELECT v.version_label
FROM vault_versions v
JOIN vault_docs d ON v.doc_id = d.id
WHERE d.project_id = ? AND d.doc_name = ? AND d.ext = ?
ORDER BY v.created_at ASC`, projectID, docName, ext)
	if err != nil {
		return out, err
	}
	defer rows.Close()

	existing := make([]string, 0)
	for rows.Next() {
		var lbl string
		if err := rows.Scan(&lbl); err == nil {
			existing = append(existing, lbl)
		}
	}
	out.ExistingVersions = existing
	if len(existing) == 0 {
		return out, nil
	}
	out.SuggestedMajor, out.SuggestedMinor = nextVersionLabels(existing)
	return out, nil
}

// FileIn copies or moves a real file into the target project folder using the flat
// versioned naming rule "<DocName>_v<VersionLabel><Ext>" and marks it active.
// Never overwrites an existing file silently.
func (s *Service) FileIn(req FileInRequest) (VaultDoc, error) {
	srcPath := strings.TrimSpace(req.SourcePath)
	if srcPath == "" {
		return VaultDoc{}, errors.New("源文件路径不能为空")
	}
	if strings.HasPrefix(srcPath, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			srcPath = filepath.Join(home, srcPath[2:])
		}
	}
	srcAbs, err := filepath.Abs(srcPath)
	if err != nil {
		return VaultDoc{}, fmt.Errorf("无效源文件路径：%w", err)
	}
	srcInfo, err := os.Stat(srcAbs)
	if err != nil {
		return VaultDoc{}, fmt.Errorf("源文件不存在或无法访问：%w", err)
	}
	if srcInfo.IsDir() {
		return VaultDoc{}, errors.New("快速归档仅支持单个文件，请选择具体文件")
	}

	proj, err := s.getProject(req.ProjectID)
	if err != nil {
		return VaultDoc{}, err
	}
	if _, err := os.Stat(proj.DirPath); err != nil {
		return VaultDoc{}, fmt.Errorf("目标项目目录不存在：%w", err)
	}

	parsedName, _, ext := parseFlatFilename(filepath.Base(srcAbs))
	docName := sanitizeFilenamePart(req.DocName)
	if docName == "" {
		docName = sanitizeFilenamePart(parsedName)
	}
	if docName == "" {
		return VaultDoc{}, errors.New("文档名称不合法")
	}

	verLabel := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(req.VersionLabel), "v"), "V")
	verLabel = sanitizeFilenamePart(verLabel)
	if verLabel == "" {
		verLabel = "1.0"
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "copy"
	}
	if mode != "copy" && mode != "move" {
		return VaultDoc{}, fmt.Errorf("不支持的归档方式：%s", mode)
	}

	targetName := fmt.Sprintf("%s_v%s%s", docName, verLabel, ext)
	destPath := filepath.Join(proj.DirPath, targetName)
	// Ensure destPath stays strictly inside proj.DirPath.
	rel, err := filepath.Rel(proj.DirPath, destPath)
	if err != nil || strings.HasPrefix(rel, "..") || strings.ContainsRune(rel, filepath.Separator) {
		return VaultDoc{}, errors.New("目标文件名包含非法路径字符")
	}

	// Strict no-overwrite guard: never clobber an existing version file silently.
	if _, err := os.Stat(destPath); err == nil {
		major, minor := nextVersionLabels([]string{verLabel})
		return VaultDoc{}, fmt.Errorf("目标文件「%s」已存在，已拒绝覆盖；请更换版本号（例如 %s 或 %s）", targetName, minor, major)
	}

	if mode == "move" {
		if err := moveFile(srcAbs, destPath); err != nil {
			return VaultDoc{}, fmt.Errorf("移动文件失败：%w", err)
		}
	} else {
		if err := copyFile(srcAbs, destPath); err != nil {
			return VaultDoc{}, fmt.Errorf("复制文件失败：%w", err)
		}
	}

	destInfo, err := os.Stat(destPath)
	if err != nil {
		return VaultDoc{}, err
	}
	now := time.Now().Unix()

	s.mu.Lock()
	docID, err := s.ensureDocLocked(proj.ID, docName, ext, now)
	if err != nil {
		s.mu.Unlock()
		return VaultDoc{}, err
	}
	verID := newID("ver")
	if _, err := s.store.DB().Exec(`
INSERT INTO vault_versions(id, doc_id, version_label, file_path, note, file_size, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
		verID, docID, verLabel, destPath, strings.TrimSpace(req.Note), destInfo.Size(), now); err != nil {
		s.mu.Unlock()
		return VaultDoc{}, err
	}
	if _, err := s.store.DB().Exec(`UPDATE vault_docs SET active_version_id = ?, updated_at = ? WHERE id = ?`, verID, now, docID); err != nil {
		s.mu.Unlock()
		return VaultDoc{}, err
	}
	s.mu.Unlock()

	return s.getDoc(docID)
}

// SetActiveVersion switches the indexed active version pointer without altering any real files on disk.
func (s *Service) SetActiveVersion(docID, versionID string) (VaultDoc, error) {
	var filePath string
	err := s.store.DB().QueryRow(`SELECT file_path FROM vault_versions WHERE id = ? AND doc_id = ?`, versionID, docID).Scan(&filePath)
	if errors.Is(err, sql.ErrNoRows) {
		return VaultDoc{}, errors.New("未找到指定文档版本")
	}
	if err != nil {
		return VaultDoc{}, err
	}
	if _, err := os.Stat(filePath); err != nil {
		return VaultDoc{}, fmt.Errorf("该版本对应的真实文件已不存在（%s），无法设为当前版本", filepath.Base(filePath))
	}

	s.mu.Lock()
	_, err = s.store.DB().Exec(`UPDATE vault_docs SET active_version_id = ?, updated_at = ? WHERE id = ?`, versionID, time.Now().Unix(), docID)
	s.mu.Unlock()
	if err != nil {
		return VaultDoc{}, err
	}
	return s.getDoc(docID)
}

// ListDocs returns logical documents (optionally filtered by projectID and fuzzy/pinyin query)
// with all flat version entries and live disk-existence verification.
func (s *Service) ListDocs(projectID, query string) ([]VaultDoc, error) {
	var rows *sql.Rows
	var err error
	rdb := s.store.ReadDB()
	if strings.TrimSpace(projectID) != "" {
		rows, err = rdb.Query(`
SELECT d.id, d.project_id, p.department, p.project, p.dir_path, d.doc_name, d.ext, d.active_version_id, d.updated_at
FROM vault_docs d
JOIN vault_projects p ON d.project_id = p.id
WHERE d.project_id = ?
ORDER BY d.updated_at DESC, d.doc_name ASC`, projectID)
	} else {
		rows, err = rdb.Query(`
SELECT d.id, d.project_id, p.department, p.project, p.dir_path, d.doc_name, d.ext, d.active_version_id, d.updated_at
FROM vault_docs d
JOIN vault_projects p ON d.project_id = p.id
ORDER BY d.updated_at DESC, d.doc_name ASC`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	docs := make([]VaultDoc, 0)
	activeByDoc := make(map[string]string)
	for rows.Next() {
		var d VaultDoc
		if err := rows.Scan(&d.ID, &d.ProjectID, &d.Department, &d.Project, &d.DirPath, &d.DocName, &d.Ext, &d.ActiveVersionID, &d.UpdatedAt); err != nil {
			return nil, err
		}
		docs = append(docs, d)
		activeByDoc[d.ID] = d.ActiveVersionID
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	versByDoc := make(map[string][]VaultVersion, len(docs))
	if len(docs) > 0 {
		var vRows *sql.Rows
		if strings.TrimSpace(projectID) != "" {
			vRows, err = rdb.Query(`
SELECT v.id, v.doc_id, v.version_label, v.file_path, v.note, v.file_size, v.created_at
FROM vault_versions v
JOIN vault_docs d ON v.doc_id = d.id
WHERE d.project_id = ?
ORDER BY v.created_at DESC`, projectID)
		} else {
			vRows, err = rdb.Query(`
SELECT id, doc_id, version_label, file_path, note, file_size, created_at
FROM vault_versions
ORDER BY created_at DESC`)
		}
		if err != nil {
			return nil, err
		}
		for vRows.Next() {
			var v VaultVersion
			if err := vRows.Scan(&v.ID, &v.DocID, &v.VersionLabel, &v.FilePath, &v.Note, &v.FileSize, &v.CreatedAt); err != nil {
				_ = vRows.Close()
				return nil, err
			}
			v.FileName = filepath.Base(v.FilePath)
			v.IsActive = v.ID == activeByDoc[v.DocID]
			_, statErr := os.Stat(v.FilePath)
			v.Exists = statErr == nil
			versByDoc[v.DocID] = append(versByDoc[v.DocID], v)
		}
		if err := vRows.Err(); err != nil {
			_ = vRows.Close()
			return nil, err
		}
		_ = vRows.Close()
	}

	qLower, qCompact := pinyin.NormalizeQuery(query)
	filtered := make([]VaultDoc, 0, len(docs))
	for i := range docs {
		d := &docs[i]
		vers := versByDoc[d.ID]
		if vers == nil {
			vers = []VaultVersion{}
		} else {
			slices.SortStableFunc(vers, func(a, b VaultVersion) int {
				if a.IsActive != b.IsActive {
					if a.IsActive {
						return -1
					}
					return 1
				}
				return compareVersionLabelsDesc(a.VersionLabel, b.VersionLabel)
			})
		}
		d.Versions = vers

		if qLower != "" {
			built := pinyin.Build(d.DocName + d.Ext + " " + d.Department + " " + d.Project)
			if pinyin.MatchScoreNormalized(&built, qLower, qCompact) == 0 {
				continue
			}
		}
		filtered = append(filtered, *d)
	}
	return filtered, nil
}

// OpenVersion opens the exact real file for versionID using the OS default app.
func (s *Service) OpenVersion(versionID string) error {
	var filePath string
	if err := s.store.DB().QueryRow(`SELECT file_path FROM vault_versions WHERE id = ?`, versionID).Scan(&filePath); err != nil {
		return errors.New("未找到指定版本记录")
	}
	if _, err := os.Stat(filePath); err != nil {
		return fmt.Errorf("真实文件已不在磁盘上：%s", filePath)
	}
	s.mu.Lock()
	hook := s.onOpenAction
	s.mu.Unlock()
	if hook != nil {
		hook()
	}
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", filePath).Start()
	case "windows":
		return exec.Command("cmd", "/c", "start", "", filePath).Start()
	default:
		return exec.Command("xdg-open", filePath).Start()
	}
}

// RevealVersion reveals the exact real file in Finder / Explorer.
func (s *Service) RevealVersion(versionID string) error {
	var filePath string
	if err := s.store.DB().QueryRow(`SELECT file_path FROM vault_versions WHERE id = ?`, versionID).Scan(&filePath); err != nil {
		return errors.New("未找到指定版本记录")
	}
	if _, err := os.Stat(filePath); err != nil {
		return fmt.Errorf("真实文件已不在磁盘上：%s", filePath)
	}
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", "-R", filePath).Start()
	case "windows":
		return exec.Command("explorer", "/select,", filePath).Start()
	default:
		return exec.Command("xdg-open", filepath.Dir(filePath)).Start()
	}
}

func (s *Service) getProject(id string) (VaultProject, error) {
	var p VaultProject
	err := s.store.DB().QueryRow(`
SELECT p.id, p.department, p.project, p.dir_path, p.created_at,
       (SELECT COUNT(1) FROM vault_docs d WHERE d.project_id = p.id) AS doc_cnt,
       (SELECT COUNT(1) FROM vault_versions v JOIN vault_docs d ON v.doc_id = d.id WHERE d.project_id = p.id) AS ver_cnt
FROM vault_projects p WHERE p.id = ?`, id).Scan(
		&p.ID, &p.Department, &p.Project, &p.DirPath, &p.CreatedAt, &p.DocCount, &p.VersionCount,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return VaultProject{}, errors.New("未找到指定部门项目")
	}
	return p, err
}

func (s *Service) getDoc(docID string) (VaultDoc, error) {
	var d VaultDoc
	err := s.store.DB().QueryRow(`
SELECT d.id, d.project_id, p.department, p.project, p.dir_path, d.doc_name, d.ext, d.active_version_id, d.updated_at
FROM vault_docs d
JOIN vault_projects p ON d.project_id = p.id
WHERE d.id = ?`, docID).Scan(
		&d.ID, &d.ProjectID, &d.Department, &d.Project, &d.DirPath, &d.DocName, &d.Ext, &d.ActiveVersionID, &d.UpdatedAt,
	)
	if err != nil {
		return VaultDoc{}, err
	}
	vers, err := s.listVersionsForDoc(d.ID, d.ActiveVersionID)
	if err != nil {
		return VaultDoc{}, err
	}
	d.Versions = vers
	return d, nil
}

func (s *Service) listVersionsForDoc(docID, activeID string) ([]VaultVersion, error) {
	rows, err := s.store.DB().Query(`
SELECT id, doc_id, version_label, file_path, note, file_size, created_at
FROM vault_versions
WHERE doc_id = ?
ORDER BY created_at DESC`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	vers := make([]VaultVersion, 0)
	for rows.Next() {
		var v VaultVersion
		if err := rows.Scan(&v.ID, &v.DocID, &v.VersionLabel, &v.FilePath, &v.Note, &v.FileSize, &v.CreatedAt); err != nil {
			return nil, err
		}
		v.FileName = filepath.Base(v.FilePath)
		v.IsActive = v.ID == activeID
		_, statErr := os.Stat(v.FilePath)
		v.Exists = statErr == nil
		vers = append(vers, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Keep active version first, then highest version label / newest.
	slices.SortStableFunc(vers, func(a, b VaultVersion) int {
		if a.IsActive != b.IsActive {
			if a.IsActive {
				return -1
			}
			return 1
		}
		return compareVersionLabelsDesc(a.VersionLabel, b.VersionLabel)
	})
	return vers, nil
}

func (s *Service) ensureDocLocked(projectID, docName, ext string, now int64) (string, error) {
	var id string
	err := s.store.DB().QueryRow(`SELECT id FROM vault_docs WHERE project_id = ? AND doc_name = ? AND ext = ?`, projectID, docName, ext).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	id = newID("doc")
	_, err = s.store.DB().Exec(`
INSERT INTO vault_docs(id, project_id, doc_name, ext, active_version_id, updated_at)
VALUES (?, ?, ?, ?, '', ?)`, id, projectID, docName, ext, now)
	return id, err
}

// parseFlatFilename extracts (docName, versionLabel, ext) from flat filenames like "方案_v2.0.docx".
func parseFlatFilename(fileName string) (docName, versionLabel, ext string) {
	ext = strings.ToLower(filepath.Ext(fileName))
	stem := strings.TrimSuffix(fileName, filepath.Ext(fileName))
	if m := versionStemRe.FindStringSubmatch(stem); len(m) == 3 {
		return strings.TrimSpace(m[1]), m[2], ext
	}
	return strings.TrimSpace(stem), "原版", ext
}

func sanitizeFilenamePart(s string) string {
	cleaned := strings.TrimSpace(unsafeCharRe.ReplaceAllString(s, ""))
	cleaned = strings.ReplaceAll(cleaned, "..", "")
	return strings.Trim(cleaned, ". ")
}

func nextVersionLabels(existing []string) (majorNext, minorNext string) {
	maxMaj, maxMin := 0, 0
	foundNumeric := false
	for _, lbl := range existing {
		parts := strings.Split(strings.TrimPrefix(strings.TrimPrefix(lbl, "v"), "V"), ".")
		if len(parts) == 0 {
			continue
		}
		maj, err := strconv.Atoi(parts[0])
		if err != nil {
			continue
		}
		minV := 0
		if len(parts) >= 2 {
			if m, err := strconv.Atoi(parts[1]); err == nil {
				minV = m
			}
		}
		if !foundNumeric || maj > maxMaj || (maj == maxMaj && minV > maxMin) {
			maxMaj, maxMin = maj, minV
			foundNumeric = true
		}
	}
	if !foundNumeric {
		return "1.0", "1.0"
	}
	return fmt.Sprintf("%d.0", maxMaj+1), fmt.Sprintf("%d.%d", maxMaj, maxMin+1)
}

func compareVersionLabelsDesc(a, b string) int {
	pa := parseNumericParts(a)
	pb := parseNumericParts(b)
	if len(pa) == 0 && len(pb) == 0 {
		return strings.Compare(b, a)
	}
	if len(pa) == 0 {
		return 1
	}
	if len(pb) == 0 {
		return -1
	}
	for i := 0; i < max(len(pa), len(pb)); i++ {
		va, vb := 0, 0
		if i < len(pa) {
			va = pa[i]
		}
		if i < len(pb) {
			vb = pb[i]
		}
		if va != vb {
			if va > vb {
				return -1
			}
			return 1
		}
	}
	return 0
}

func parseNumericParts(lbl string) []int {
	trimmed := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(lbl), "v"), "V")
	raw := strings.Split(trimmed, ".")
	out := make([]int, 0, len(raw))
	for _, p := range raw {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil
		}
		out = append(out, n)
	}
	return out
}

func normalizeDir(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("目录路径不能为空")
	}
	if strings.HasPrefix(trimmed, "~/") || trimmed == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			if trimmed == "~" {
				trimmed = home
			} else {
				trimmed = filepath.Join(home, trimmed[2:])
			}
		}
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("无效目录路径：%w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("目录不存在或无权限访问：%w", err)
	}
	if !info.IsDir() {
		return "", errors.New("所选路径不是文件夹")
	}
	return filepath.Clean(abs), nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}

func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	if err := copyFile(src, dst); err != nil {
		return err
	}
	return os.Remove(src)
}

func newID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}
