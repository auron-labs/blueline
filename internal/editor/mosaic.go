package editor

// mosaic.go: the header's Tidy canvas action.

// canMosaic reports whether the canvas has several top-level designs or
// sections to arrange.
func (cv *canvas) canMosaic() bool {
	return cv.DrawParent() == nil && cv.CanTidy()
}

// mosaic arranges the top-level designs and sections in rows shaped like the
// view, then fits them in view.
func (cv *canvas) mosaic() {
	if !cv.canMosaic() {
		return
	}
	if err := cv.Tidy(cv.viewW / cv.viewH); err != nil {
		cv.Status = err.Error()
		return
	}
	cv.zoomFitAll()
}
