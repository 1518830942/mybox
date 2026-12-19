package updater

import (
	"context"
	"errors"
	"testing"
)

type fakePending struct {
	ver        string
	notes      string
	installErr error
}

func (f *fakePending) Version() string { return f.ver }
func (f *fakePending) Notes() string   { return f.notes }
func (f *fakePending) Install(_ context.Context, progress func(downloaded, total int64)) error {
	if progress != nil {
		progress(512, 1024)
		progress(1024, 1024)
	}
	return f.installErr
}

type fakeBackend struct {
	enabled    bool
	curVer     string
	rolledBack string
	confirmed  bool
	relaunched bool
	pending    PendingUpdate
	checkErr   error
}

func (f *fakeBackend) Enabled() bool                                  { return f.enabled }
func (f *fakeBackend) CurrentVersion() string                         { return f.curVer }
func (f *fakeBackend) ConfirmStart()                                  { f.confirmed = true }
func (f *fakeBackend) RolledBack() string                             { return f.rolledBack }
func (f *fakeBackend) Check(_ context.Context) (PendingUpdate, error) { return f.pending, f.checkErr }
func (f *fakeBackend) Relaunch()                                      { f.relaunched = true }

func TestUpdaterCheckInstallAndRelaunchLifecycle(t *testing.T) {
	fb := &fakeBackend{
		enabled: true,
		curVer:  "2.2.0",
		pending: &fakePending{
			ver:   "2.3.0",
			notes: "新增快捷功能与稳定性修复",
		},
	}

	svc := New(Options{Backend: fb})
	var statuses []Status
	svc.SetOnChange(func(st State) {
		statuses = append(statuses, st.Status)
	})

	svc.ConfirmStart()
	if !fb.confirmed {
		t.Fatalf("expected ConfirmStart forwarded to backend")
	}

	st, err := svc.Check(context.Background())
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if st.Status != StatusAvailable || st.LatestVersion != "2.3.0" || !st.AutoUpdateReady {
		t.Fatalf("unexpected available state: %+v", st)
	}

	st, err = svc.Install(context.Background())
	if err != nil {
		t.Fatalf("Install failed: %v", err)
	}
	if st.Status != StatusInstalled || st.Progress != 1 {
		t.Fatalf("unexpected installed state: %+v", st)
	}

	svc.Relaunch()
	if !fb.relaunched {
		t.Fatalf("expected Relaunch forwarded to backend")
	}
	if len(statuses) < 3 {
		t.Fatalf("expected state transition callbacks, got %v", statuses)
	}
}

func TestUpdaterUpToDateRollbackAndError(t *testing.T) {
	fb := &fakeBackend{
		enabled:    true,
		curVer:     "2.2.0",
		rolledBack: "2.3.0",
	}
	svc := New(Options{Backend: fb})
	svc.ConfirmStart()
	if svc.State().RolledBackFrom != "2.3.0" {
		t.Fatalf("expected rollback version surfaced, got %+v", svc.State())
	}

	st, err := svc.Check(context.Background())
	if err != nil || st.Status != StatusUpToDate {
		t.Fatalf("expected up_to_date, got st=%+v err=%v", st, err)
	}

	fb.checkErr = errors.New("network timeout")
	st, err = svc.Check(context.Background())
	if err == nil || st.Status != StatusError {
		t.Fatalf("expected error state, got st=%+v err=%v", st, err)
	}
}

func TestCompareSemver(t *testing.T) {
	if compareSemver("3.0.0", "2.2.0") != 1 {
		t.Fatal("expected 3.0.0 > 2.2.0")
	}
	if compareSemver("2.2.0", "2.1.0") != 1 {
		t.Fatal("expected 2.2.0 > 2.1.0")
	}
	if compareSemver("v3.0.0", "3.0.0") != 0 {
		t.Fatal("expected v3.0.0 == 3.0.0")
	}
	if compareSemver("2.1.9", "2.2.0") != -1 {
		t.Fatal("expected 2.1.9 < 2.2.0")
	}
}

func TestDefaultVersionIsV3(t *testing.T) {
	if DefaultVersion != "3.0.0" {
		t.Fatalf("expected DefaultVersion 3.0.0, got %q", DefaultVersion)
	}
	svc := New(Options{Backend: &fakeBackend{}})
	if got := svc.State().CurrentVersion; got != "3.0.0" {
		t.Fatalf("expected fallback CurrentVersion 3.0.0, got %q", got)
	}
}
