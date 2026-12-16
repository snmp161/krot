package app

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
)

// SPEC 6.11, 8.2 T67: отсутствие существующего предка завершает обход корнем.
func TestExistingAncestorRootFallback(t *testing.T) {
	original := statFile
	defer func() { statFile = original }()
	statFile = func(path string) (fs.FileInfo, error) { return nil, fs.ErrNotExist }

	if accessWOK("/") {
		t.Fatal("accessWOK succeeded without an existing ancestor")
	}
	if got := nearestExisting("/"); got != "/" {
		t.Fatalf("nearestExisting = %q; want /", got)
	}
}

// SPEC 6.11, 8.2 T67: ошибки Stat и незаписываемый предок попадают в doctor.
func TestDoctorDirsStatAndWriteErrors(t *testing.T) {
	e := newEnv(t)
	original := statFile
	defer func() { statFile = original }()
	statFile = func(path string) (fs.FileInfo, error) {
		if path == e.app.Paths.WGDir {
			return nil, errors.New("injected stat failure")
		}
		return nil, fs.ErrNotExist
	}

	var lines []docLine
	e.app.doctorDirs(func(check, status, detail string) {
		lines = append(lines, docLine{check: check, status: status, detail: detail})
	})
	if len(lines) != 3 {
		t.Fatalf("doctor lines = %d; want 3", len(lines))
	}
	for _, line := range lines {
		if line.status != "fail" {
			t.Errorf("line = %+v; want fail", line)
		}
	}
	if !strings.Contains(lines[0].detail, "injected stat failure") {
		t.Errorf("first detail = %q", lines[0].detail)
	}
	for _, line := range lines[1:] {
		if !strings.Contains(line.detail, "is not writable") {
			t.Errorf("detail = %q; want not writable", line.detail)
		}
	}
}
