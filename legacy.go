// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"

	"github.com/jmaslak/go-adhd-dash/internal/backup"
	"github.com/jmaslak/go-adhd-dash/internal/checklist"
	"github.com/jmaslak/go-adhd-dash/internal/db"
	"github.com/jmaslak/go-adhd-dash/internal/users"
)

// moveOldFiles gives the files kept at their defaults the names those have
// now, saying what it did.
func moveOldFiles(o options) error {
	// They were dotfiles once; those are moved to their visible names.
	for _, f := range []struct{ path, def string }{
		{o.usersFile, users.DefaultPath()},
		{o.checklistJSON, checklist.DefaultJSONPath()},
		{o.auditFile, defaultAuditPath()},
	} {
		if f.path != f.def {
			continue
		}
		if said, err := moveLegacy(f.path); err != nil {
			return fmt.Errorf("moving the old %s: %w", f.path, err)
		} else if said != "" {
			log.Print(said)
		}
	}

	// The database at its default was named for the checklists, when it
	// held only them; it is renamed.
	if o.dbPath == db.DefaultPath() {
		if said, err := moveOldDB(o.dbPath); err != nil {
			return err
		} else if said != "" {
			log.Print(said)
		}
	}
	return nil
}

// moveLegacy gives path the file that was kept, before the files were
// visible, under its name with a dot before it, if there is one and path
// has none yet, reporting what it did. With both, path is left as it is,
// and the old one too, for someone to look at.
func moveLegacy(path string) (string, error) {
	old := filepath.Join(filepath.Dir(path), "."+filepath.Base(path))
	if _, err := os.Lstat(old); errors.Is(err, fs.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	switch _, err := os.Lstat(path); {
	case err == nil:
		return fmt.Sprintf("both %s and %s exist; using %s, and leaving %s alone", path, old, path, old), nil
	case !errors.Is(err, fs.ErrNotExist):
		return "", err
	}
	if err := os.Rename(old, path); err != nil {
		return "", err
	}
	return fmt.Sprintf("moved %s to %s", old, path), nil
}

// moveOldDB gives path, the database's default, the database kept at its
// old default, adhd-dash-checklists.db, if there is one and path has none
// yet, reporting what it did. With both, path is used, and the old one
// left alone. An older server still using the old one, holding its lock,
// is not moved under: that is an error.
func moveOldDB(path string) (string, error) {
	old := db.OldDefaultPath()
	if _, err := os.Lstat(old); errors.Is(err, fs.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	switch _, err := os.Lstat(path); {
	case err == nil:
		return fmt.Sprintf("both %s and %s exist; using %s, and leaving %s alone", path, old, path, old), nil
	case !errors.Is(err, fs.ErrNotExist):
		return "", err
	}
	unlock, err := backup.Lock(backup.LockPath(old))
	if errors.Is(err, backup.ErrInUse) {
		return "", fmt.Errorf("an older adhd-dash is using %s; stop it, so that it can be renamed %s", old, path)
	} else if err != nil {
		return "", err
	}
	defer unlock()
	moved, err := db.Move(old, path)
	if err != nil || !moved {
		return "", err
	}
	// Removed while held, so that no server takes it meanwhile; where
	// there is no flock, there is none.
	if err := os.Remove(backup.LockPath(old)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return fmt.Sprintf("moved %s to %s", old, path), nil
}
