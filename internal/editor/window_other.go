//go:build !darwin

package editor

import "github.com/egoist/mygo"

func disableWindowAnimation(*mygo.Window) {}
