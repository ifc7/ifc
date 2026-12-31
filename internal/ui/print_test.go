package ui

import (
	"bytes"
	"io"
	"os"
	"testing"
)

// R1: with Quiet set, the message printers and the spinner write nothing.
func TestQuiet_PrintersAndSpinnerWriteNothing(t *testing.T) {
	setup(t, nil)
	Quiet = true
	t.Cleanup(func() { Quiet = false })

	var b bytes.Buffer
	Fsuccessln(&b, "ok")
	Fwarnln(&b, "warn")
	Finfoln(&b, "info")
	FprintMessages(&b, []string{"Skipped x", "x is up to date", "Pushed x"})
	if b.Len() != 0 {
		t.Errorf("printers wrote %q", b.String())
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stderr
	os.Stderr = w
	StartSpinner("Waiting...")()
	os.Stderr = orig
	_ = w.Close()
	got, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("spinner wrote %q", got)
	}
}
