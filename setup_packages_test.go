package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Optional integration with actual outputs of tools/build_quad_windows.sh.
// Never start an executable or touch the user's real installation.
func releaseFiles(t *testing.T, root string) string {
	t.Helper()
	from := t.TempDir()
	for _, name := range assets {
		src := filepath.Join(root, "dist", name)
		if filepath.Ext(name) == ".md" || filepath.Ext(name) == ".txt" {
			src = filepath.Join(root, name)
		}
		if err := copyAsset(src, filepath.Join(from, name)); err != nil {
			t.Fatal(err)
		}
	}
	return from
}

func TestSetupRealReinstall(t *testing.T) {
	root := os.Getenv("MW_SETUP_INCOMING")
	if root == "" {
		t.Skip("requires a built package")
	}
	checkReinstall(t, releaseFiles(t, root))
}

func TestSetupRealUpdate(t *testing.T) {
	if os.Getenv("MW_SETUP_PREVIOUS") == "" || os.Getenv("MW_SETUP_INCOMING") == "" {
		t.Skip("requires two built packages")
	}
	src := releaseFiles(t, os.Getenv("MW_SETUP_INCOMING"))
	for _, oldRoot := range filepath.SplitList(os.Getenv("MW_SETUP_PREVIOUS")) {
		old := releaseFiles(t, oldRoot)
		before := previousPreview(old)
		if before == "" {
			t.Fatal("unknown previous package", oldRoot)
		}
		for _, action := range []string{"commit", "rollback", "remove-before", "remove-after"} {
			t.Run(filepath.Base(filepath.Dir(oldRoot))+"-"+action, func(t *testing.T) {
				local := t.TempDir()
				dest, err := installBundle(old, local)
				if err != nil {
					t.Fatal(err)
				}
				personal := filepath.Join(dest, "пользователь.gdpack")
				if err = os.WriteFile(personal, []byte("unchanged"), 0600); err != nil {
					t.Fatal(err)
				}
				plan, err := planUpdate(src, dest)
				if err != nil || !plan.installed || plan.replace != before || plan.pending != nil {
					t.Fatal(plan, err)
				}
				tx, err := beginPreview(src, dest, before, updateWindow, true)
				if err != nil {
					t.Fatal(err)
				}
				want := tx.After
				switch action {
				case "commit", "remove-after":
					if err = tx.publish(src, dest, os.Rename); err != nil {
						t.Fatal(err)
					}
					retry, err := planUpdate(src, dest)
					if err != nil || retry.pending == nil || *retry.pending != *tx {
						t.Fatal("retry lost window or autostart", err)
					}
					if action == "commit" {
						if err = commitPreview(src, dest); err != nil {
							t.Fatal(err)
						}
						if err = commitPreview(src, dest); err != nil {
							t.Fatal("second commit", err)
						}
					} else if err = retireBeforeRemoval(dest); err != nil {
						t.Fatal(err)
					}
				case "rollback":
					want = before
					n := 0
					err = tx.publish(src, dest, func(a, b string) error {
						n++
						if n == 2*len(assets) {
							return os.ErrPermission
						}
						return os.Rename(a, b)
					})
					if !errors.Is(err, os.ErrPermission) {
						t.Fatal("rollback failure not surfaced", err)
					}
					if err = tx.finish(src, dest, true); err != nil {
						t.Fatal(err)
					}
				case "remove-before":
					want = before
					if err = retireBeforeRemoval(dest); err != nil {
						t.Fatal(err)
					}
				}
				if got, err := previewDigest(dest); err != nil || got != want {
					t.Fatal("wrong final digest", got, err)
				}
				if tx, err := readPreview(dest); err != nil || tx != nil {
					t.Fatal("journal not retired", err)
				}
				if data, err := os.ReadFile(personal); err != nil || string(data) != "unchanged" {
					t.Fatal("user file changed")
				}
			})
		}
	}
}
