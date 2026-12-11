//go:build !unix

package project

// Lock is a no-op on platforms without flock. Releases target only linux and darwin.
func Lock() (unlock func(), err error) {
	return func() {}, nil
}
