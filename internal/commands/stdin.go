package commands

import (
	"errors"

	"github.com/ifc7/ifc/internal/pkg/fileio"
)

// atMostOneStdin fails when more than one input is "-". Standard input is a
// single stream: the first read takes all of it and the second gets nothing,
// which would otherwise surface as a confusing parse error. Empty inputs are
// ignored, so an unset flag can be passed in.
func atMostOneStdin(inputs ...string) error {
	n := 0
	for _, in := range inputs {
		if fileio.IsStdin(in) {
			n++
		}
	}
	if n > 1 {
		return errors.New("only one input can be -: standard input can be read once")
	}
	return nil
}
