package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"strings"
	"testing"
)

func buildTarGz(t *testing.T, entries []struct {
	name     string
	body     string
	typeflag byte
	linkname string
}) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		tf := e.typeflag
		if tf == 0 {
			tf = tar.TypeReg
		}
		hdr := &tar.Header{
			Name:     e.name,
			Mode:     0o644,
			Size:     int64(len(e.body)),
			Typeflag: tf,
			Linkname: e.linkname,
		}
		if tf != tar.TypeReg {
			hdr.Size = 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("write header: %v", err)
		}
		if tf == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatalf("write body: %v", err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	return buf.Bytes()
}

func TestExtractSafeTarGzRejectsTraversalAndSymlinks(t *testing.T) {
	// 1. Path traversal rejected
	badTraversal := buildTarGz(t, []struct {
		name     string
		body     string
		typeflag byte
		linkname string
	}{
		{name: "../evil.txt", body: "pwned"},
	})
	if _, err := extractSafeTarGz(badTraversal); err == nil || !strings.Contains(err.Error(), "path traversal") {
		t.Fatalf("expected path traversal rejection, got %v", err)
	}

	// 2. Absolute path rejected
	badAbs := buildTarGz(t, []struct {
		name     string
		body     string
		typeflag byte
		linkname string
	}{
		{name: "/etc/passwd", body: "root"},
	})
	if _, err := extractSafeTarGz(badAbs); err == nil {
		t.Fatalf("expected absolute path rejection")
	}

	// 3. Symlink entry rejected
	badSym := buildTarGz(t, []struct {
		name     string
		body     string
		typeflag byte
		linkname string
	}{
		{name: "SKILL.md", typeflag: tar.TypeSymlink, linkname: "/etc/passwd"},
	})
	if _, err := extractSafeTarGz(badSym); err == nil || !strings.Contains(err.Error(), "non-regular") {
		t.Fatalf("expected symlink rejection, got %v", err)
	}

	// 4. Clean archive extracts with 0755 on .sh and 0644 on markdown
	good := buildTarGz(t, []struct {
		name     string
		body     string
		typeflag byte
		linkname string
	}{
		{name: "SKILL.md", body: "# Skill"},
		{name: "scripts/wg.sh", body: "#!/bin/sh\necho ok\n"},
	})
	files, err := extractSafeTarGz(good)
	if err != nil {
		t.Fatalf("clean archive failed: %v", err)
	}
	if files["SKILL.md"].mode != 0o644 || files["scripts/wg.sh"].mode != 0o755 {
		t.Fatalf("unexpected file modes: md=%o sh=%o", files["SKILL.md"].mode, files["scripts/wg.sh"].mode)
	}
}

func TestValidateArchiveURLAndSemver(t *testing.T) {
	t.Setenv("WG_SKILLS_INDEX_URL", "")
	if err := validateArchiveURL(DefaultIndexURL, "https://github.com/wundergraph/skills/releases/download/v1.2.0/skill-cosmo-quickstart-1.2.0.tar.gz"); err != nil {
		t.Fatalf("official GitHub release URL rejected: %v", err)
	}
	if err := validateArchiveURL(DefaultIndexURL, "https://evil.example.com/skill.tar.gz"); err == nil {
		t.Fatalf("expected untrusted archive host to be rejected")
	}
	if err := validateArchiveURL(DefaultIndexURL, "http://github.com/wundergraph/skills/releases/download/v1.2.0/skill.tar.gz"); err == nil {
		t.Fatalf("expected plain http GitHub URL to be rejected")
	}

	if CompareSemver("1.2.0", "1.1.2") != 1 || CompareSemver("1.1.2", "1.1.2") != 0 || CompareSemver("1.0.9", "1.1.0") != -1 {
		t.Fatalf("CompareSemver ordering failed")
	}
}
