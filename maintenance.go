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
	"time"

	"github.com/jmaslak/go-adhd-dash/internal/backup"
	"github.com/jmaslak/go-adhd-dash/internal/certs"
)

// maintain does what o asks for in place of serving, a backup made or
// restored, reporting whether it asked for one.
func maintain(o options) (done bool, err error) {
	switch {
	case o.doBackup && o.restoreFrom != "":
		return true, errors.New("-backup and -restore cannot be used together")
	case o.doBackup:
		path, err := backup.Create(o.backupDir, o.files(), time.Now())
		if err != nil {
			return true, err
		}
		log.Printf("backed up to %s", path)
		return true, nil
	case o.restoreFrom != "":
		return true, restore(o.restoreFrom, o.backupDir, o.files())
	}
	return false, nil
}

// restore restores files from the backup at path, or, if path names no
// directory and is not in the current one, from that file in dir, and
// says what it did.
func restore(path, dir string, files backup.Files) error {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) && filepath.Base(path) == path {
		path = filepath.Join(dir, path)
	}
	r, err := backup.Restore(path, files, dir, time.Now())
	if err != nil {
		return err
	}
	if r.Saved != "" {
		log.Printf("backed up what was there to %s", r.Saved)
	}
	if r.Users {
		log.Printf("restored %s from %s, made %s", files.Users, path, r.Created.Local().Format(time.DateTime))
	}
	if r.Tasklists > 0 {
		log.Printf("restored the tasklists of %d users in %s from %s, made %s", r.Tasklists, files.Tasklists, path, r.Created.Local().Format(time.DateTime))
	}
	if r.DB {
		log.Printf("restored %s from %s, made %s", files.DB, path, r.Created.Local().Format(time.DateTime))
	}
	return nil
}

// importCert imports the certificate in certFile, with its key in keyFile,
// into dir for the names it is for, and those in domainFile it is good for
// by a wildcard, saying what it did.
func importCert(dir, domainFile, certFile, keyFile string) error {
	if certFile == "" || keyFile == "" {
		return errors.New("-tls-import-cert and -tls-import-key go together")
	}
	var domains []string
	if data, err := os.ReadFile(domainFile); err == nil {
		if domains, err = certs.ParseDomains(string(data)); err != nil {
			return fmt.Errorf("%s: %v", domainFile, err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	certPEM, err := os.ReadFile(certFile)
	if err != nil {
		return err
	}
	keyPEM, err := os.ReadFile(keyFile)
	if err != nil {
		return err
	}
	imported, err := certs.Import(dir, domains, certPEM, keyPEM, time.Now())
	for _, im := range imported {
		if im.Kept {
			log.Printf("kept the certificate for %s in %s, expiring %s, no sooner than %s's", im.Domain, dir, im.NotAfter.Local().Format(time.DateTime), certFile)
		} else {
			log.Printf("imported the certificate for %s into %s, expiring %s", im.Domain, dir, im.NotAfter.Local().Format(time.DateTime))
		}
	}
	if err != nil {
		return fmt.Errorf("importing %s: %v", certFile, err)
	}
	return nil
}
