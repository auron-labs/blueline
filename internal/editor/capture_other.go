//go:build !darwin

package editor

import "errors"

const captureSupported = false

func runScreenCapture(string) error { return errors.New("window capture needs macOS") }
