// Command pack writes the archives of a version for scripts/release.sh. The tar and gzip of a Mac and of Linux
// write different bytes for the same files, and then nobody could compare what GitHub built with a build of their own.
//
//	pack folder FOLDER PROGRAM SECONDS   everything in the folder, with this one date for all of it
//	pack gzip                            what comes in
//
// Both write to the standard output.
package main

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string, in io.Reader, out io.Writer) error {
	small, err := gzip.NewWriterLevel(out, gzip.BestCompression)
	if err != nil {
		return err
	}
	switch {
	case len(args) == 1 && args[0] == "gzip":
		_, err = io.Copy(small, in)
	case len(args) == 4 && args[0] == "folder":
		var seconds int64
		if seconds, err = strconv.ParseInt(args[3], 10, 64); err == nil {
			err = folder(small, args[1], args[2], time.Unix(seconds, 0))
		}
	default:
		return errors.New("usage: pack folder FOLDER PROGRAM SECONDS, or pack gzip")
	}
	return errors.Join(err, small.Close())
}

func folder(out io.Writer, path, program string, date time.Time) error {
	files, err := os.ReadDir(path) // sorted by name
	if err != nil {
		return err
	}
	name, all := filepath.Base(path), tar.NewWriter(out)
	head := tar.Header{Typeflag: tar.TypeDir, Name: name + "/", Mode: 0o755, ModTime: date, Format: tar.FormatUSTAR}
	if err := all.WriteHeader(&head); err != nil {
		return err
	}
	for _, file := range files {
		if !file.Type().IsRegular() {
			return fmt.Errorf("%s isn't a file", file.Name())
		}
		content, err := os.ReadFile(filepath.Join(path, file.Name()))
		if err != nil {
			return err
		}
		head := tar.Header{Typeflag: tar.TypeReg, Name: name + "/" + file.Name(), Mode: 0o644, Size: int64(len(content)), ModTime: date, Format: tar.FormatUSTAR}
		if file.Name() == program {
			head.Mode = 0o755
		}
		if err := all.WriteHeader(&head); err != nil {
			return err
		}
		if _, err := all.Write(content); err != nil {
			return err
		}
	}
	return all.Close()
}
