package backup

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"workbench/internal/database"
)

func TestCutOffBackupSaysHowToTryAgain(t *testing.T) {
	for _, err := range []error{errDamaged, errNotOne} {
		if !strings.Contains(err.Error(), "complete backup") {
			t.Error(err)
		}
	}
}

// The app and a team use the same archive. Only a move from the app leaves a queue without its computer.
func TestBackupKeepsWhereItCameFrom(t *testing.T) {
	for _, local := range []bool{true, false} {
		var first header
		if err := json.Unmarshal([]byte(fmt.Sprintf(`{"format":1,"local":%t}`, local)), &first); err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(first)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte(`"local":true`)) != local {
			t.Error("lost the app marker")
		}
	}
}

func TestCheckAppAndServerBackups(t *testing.T) {
	for _, local := range []bool{true, false} {
		var data bytes.Buffer
		to := writer{tar: tar.NewWriter(&data), sum: sha256.New()}
		if err := to.addJSON(firstName, header{Format: format, Local: local, Database: database.Latest()}); err != nil {
			t.Fatal(err)
		}
		if err := to.add(databaseName+"000001", 1, strings.NewReader("x")); err != nil {
			t.Fatal(err)
		}
		if _, err := Check(bytes.NewReader(data.Bytes())); !errors.Is(err, errDamaged) {
			t.Fatal("accepted a partial backup", err)
		}
		if err := to.addJSON(lastName, trailer{SHA256: hex.EncodeToString(to.sum.Sum(nil))}); err != nil {
			t.Fatal(err)
		}
		if err := to.tar.Close(); err != nil {
			t.Fatal(err)
		}
		for _, read := range []func(io.Reader) (Report, error){Check, CheckNewerToo} {
			report, err := read(bytes.NewReader(data.Bytes()))
			if err != nil || report.Local != local {
				t.Fatalf("local %t: %+v, %v", local, report, err)
			}
		}
		_, err := restore(t.Context(), "", nil, bytes.NewReader(data.Bytes()), database.Latest()-1, false)
		if !errors.Is(err, database.ErrNewer) {
			t.Fatal("older server failed to refuse before opening the database", err)
		}
	}
}
