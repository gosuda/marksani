package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"

	"github.com/gosuda/marksani/internal/corpus"
)

const staging = ".convert"

type fetchInput func(url, digest string) ([]byte, error)

func main() {
	if err := regenerate(directory, download); err != nil {
		log.Fatal(err)
	}
}

// Stage on the same filesystem. The exclusive directory also prevents two
// converters from publishing interleaved pairs. Retain it if rollback fails.
func regenerate(dir string, fetch fetchInput) (err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	if err = root.Mkdir(staging, 0o700); err != nil {
		return fmt.Errorf("create staging directory: %w", err)
	}
	var retain bool
	defer func() {
		if !retain {
			err = errors.Join(err, root.RemoveAll(staging))
		}
	}()
	if err = stage(root, fetch); err != nil {
		return err
	}
	retain, err = publish(root)
	return err
}

func stage(root *os.Root, fetch fetchInput) error {
	notice, readErr := root.ReadFile("NOTICE")
	if readErr != nil {
		return readErr
	}
	pins := pin.FindAllStringSubmatch(string(notice), -1)
	if len(pins) != 2 {
		return errors.New("expected two source pins in NOTICE")
	}
	for i, family := range []string{"commonmark", "gfm"} {
		data, err := fetch(pins[i][1], pins[i][2])
		if err != nil {
			return fmt.Errorf("fetch %s: %w", family, err)
		}
		rows, err := generate(family, pins[i][1], data)
		if err != nil {
			return fmt.Errorf("generate %s: %w", family, err)
		}
		if err := root.WriteFile(staging+"/"+family+".jsonl", rows, 0o600); err != nil {
			return err
		}
	}
	files, err := fs.Sub(root.FS(), staging)
	if err != nil {
		return err
	}
	if _, err := corpus.Load(files); err != nil {
		return fmt.Errorf("validate staged corpus: %w", err)
	}
	return nil
}

// Two renames are not an atomic pair. Only the first file needs a backup
// because no replacement follows the second rename.
func publish(root *os.Root) (retain bool, err error) {
	const (
		first  = "commonmark.jsonl"
		second = "gfm.jsonl"
		backup = staging + "/commonmark.previous"
	)
	missing, err := prepare(root, first, second, backup)
	if err != nil {
		return false, err
	}
	if err = root.Rename(staging+"/"+first, first); err != nil {
		return false, err
	}
	if err = root.Rename(staging+"/"+second, second); err != nil {
		if rollback := restore(root, first, backup, missing); rollback != nil {
			return true, errors.Join(err, fmt.Errorf("rollback failed, inspect %s: %w", staging, rollback))
		}
		return false, err
	}
	return false, nil
}

func restore(root *os.Root, first, backup string, missing bool) error {
	if missing {
		return root.Remove(first)
	}
	return root.Rename(backup, first)
}

// Set permissions after validation, before either rename. Creating a file
// with the destination mode alone would still apply the process umask.
func prepare(root *os.Root, first, second, backup string) (bool, error) {
	if err := copyPermissions(root, second, staging+"/"+second); err != nil {
		return false, err
	}
	old, err := root.ReadFile(first)
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if err = root.WriteFile(backup, old, 0o600); err != nil {
		return false, err
	}
	return false, copyPermissions(root, first, staging+"/"+first, backup)
}

func copyPermissions(root *os.Root, destination string, files ...string) error {
	info, err := root.Stat(destination)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, name := range files {
		if err = root.Chmod(name, info.Mode().Perm()); err != nil {
			return err
		}
	}
	return nil
}
