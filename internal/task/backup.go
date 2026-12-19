package task

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/bluelightgit/octopus/internal/op"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Write the existing import format, without log bodies, once per UTC day.
// Only files matching this task's naming convention are rotated.
func dailyBackup(ctx context.Context, dir string, now time.Time, keep int) (string, error) {
	if keep < 1 || keep > 90 {
		return "", fmt.Errorf("retention outside 1..90 days")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	name := "octopus-" + now.UTC().Format("2006-01-02") + ".json"
	path := filepath.Join(dir, name)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		dump, e := op.DBExportAll(ctx, false, true)
		if e != nil {
			return "", e
		}
		f, e := os.CreateTemp(dir, ".snapshot-*")
		if e != nil {
			return "", e
		}
		defer os.Remove(f.Name())
		e = json.NewEncoder(f).Encode(dump)
		if e == nil {
			e = f.Sync()
		}
		closeErr := f.Close()
		if e != nil {
			return "", e
		}
		if closeErr != nil {
			return "", closeErr
		}
		if e = os.Rename(f.Name(), path); e != nil {
			return "", e
		}
	} else if err != nil {
		return "", err
	}
	entries, e := os.ReadDir(dir)
	if e != nil {
		return "", e
	}
	var names []string
	for _, item := range entries {
		if !item.Type().IsRegular() {
			continue
		}
		if _, e := time.Parse("octopus-2006-01-02.json", item.Name()); e == nil {
			names = append(names, item.Name())
		}
	}
	sort.Strings(names)
	for len(names) > keep {
		if e := os.Remove(filepath.Join(dir, names[0])); e != nil {
			return "", e
		}
		names = names[1:]
	}
	return name, nil
}
