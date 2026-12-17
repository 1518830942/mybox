package vault

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/local/mybox/internal/store"
)

func TestVaultFlatVersioningSwitchConflictAndExternalDelete(t *testing.T) {
	baseDir := t.TempDir()
	projDir := filepath.Join(baseDir, "研发部", "智慧园区")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatalf("mkdir project: %v", err)
	}
	// Pre-existing flat v1.0 file on disk.
	v1Path := filepath.Join(projDir, "总体方案_v1.0.docx")
	if err := os.WriteFile(v1Path, []byte("version-1"), 0o644); err != nil {
		t.Fatalf("write v1: %v", err)
	}

	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	svc := New(st)

	// 1. Scan existing baseDir/<部门>/<项目> structure.
	projects, err := svc.ScanBaseDir(baseDir)
	if err != nil || len(projects) != 1 {
		t.Fatalf("ScanBaseDir failed: projects=%+v err=%v", projects, err)
	}
	if projects[0].Department != "研发部" || projects[0].Project != "智慧园区" || projects[0].VersionCount != 1 {
		t.Fatalf("unexpected scanned project: %+v", projects[0])
	}
	projID := projects[0].ID

	// 2. SuggestVersion for a new draft should propose 2.0 (major) and 1.1 (minor).
	draftPath := filepath.Join(t.TempDir(), "总体方案.docx")
	if err := os.WriteFile(draftPath, []byte("version-2"), 0o644); err != nil {
		t.Fatalf("write draft: %v", err)
	}
	sug, err := svc.SuggestVersion(projID, draftPath)
	if err != nil {
		t.Fatalf("SuggestVersion failed: %v", err)
	}
	if sug.DocName != "总体方案" || sug.SuggestedMajor != "2.0" || sug.SuggestedMinor != "1.1" {
		t.Fatalf("unexpected suggestion: %+v", sug)
	}

	// 3. FileIn v2.0 (copy mode) -> both flat files exist on disk!
	doc, err := svc.FileIn(FileInRequest{
		SourcePath:   draftPath,
		ProjectID:    projID,
		DocName:      "总体方案",
		VersionLabel: "2.0",
		Mode:         "copy",
		Note:         "评审修改版",
	})
	if err != nil {
		t.Fatalf("FileIn v2.0 failed: %v", err)
	}
	v2Path := filepath.Join(projDir, "总体方案_v2.0.docx")
	if _, err := os.Stat(v1Path); err != nil {
		t.Fatalf("v1.0 real file must remain on disk: %v", err)
	}
	if _, err := os.Stat(v2Path); err != nil {
		t.Fatalf("v2.0 real file must exist flat in project dir: %v", err)
	}
	if _, err := os.Stat(draftPath); err != nil {
		t.Fatalf("copy mode must preserve source draft: %v", err)
	}
	if len(doc.Versions) != 2 || !doc.Versions[0].IsActive || doc.Versions[0].VersionLabel != "2.0" {
		t.Fatalf("expected v2.0 active and listed first, got %+v", doc.Versions)
	}

	// 4. Conflict guard: filing v2.0 again must be rejected without clobbering disk file.
	if _, err := svc.FileIn(FileInRequest{
		SourcePath:   draftPath,
		ProjectID:    projID,
		DocName:      "总体方案",
		VersionLabel: "2.0",
		Mode:         "copy",
	}); err == nil {
		t.Fatalf("expected overwrite conflict error for duplicate v2.0")
	}

	// 5. Switch active version back to v1.0 -> index updates, both real files stay untouched.
	var v1ID string
	for _, v := range doc.Versions {
		if v.VersionLabel == "1.0" {
			v1ID = v.ID
		}
	}
	switched, err := svc.SetActiveVersion(doc.ID, v1ID)
	if err != nil {
		t.Fatalf("SetActiveVersion to v1.0 failed: %v", err)
	}
	if switched.ActiveVersionID != v1ID || switched.Versions[0].VersionLabel != "1.0" {
		t.Fatalf("expected v1.0 active after switch, got %+v", switched)
	}

	// 6. Pinyin search across docs: "ztfa" -> matches 总体方案.
	found, err := svc.ListDocs("", "ztfa")
	if err != nil || len(found) != 1 || found[0].DocName != "总体方案" {
		t.Fatalf("pinyin doc search failed: %+v err=%v", found, err)
	}

	// 7. External deletion detection: delete v2.0 outside app, ListDocs marks Exists=false & SetActiveVersion refuses.
	_ = os.Remove(v2Path)
	docsAfter, err := svc.ListDocs(projID, "")
	if err != nil || len(docsAfter) != 1 {
		t.Fatalf("ListDocs after delete: %v", err)
	}
	var v2ID string
	var v2Exists bool
	for _, v := range docsAfter[0].Versions {
		if v.VersionLabel == "2.0" {
			v2ID = v.ID
			v2Exists = v.Exists
		}
	}
	if v2Exists {
		t.Fatalf("expected deleted v2.0 to report Exists=false")
	}
	if _, err := svc.SetActiveVersion(doc.ID, v2ID); err == nil {
		t.Fatalf("expected SetActiveVersion on missing file to fail")
	}
}
