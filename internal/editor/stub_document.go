package editor

import "github.com/auron-labs/mygo"

// stubDocument is a design with no mygo document behind it, for editors made
// without the app: the harness's and tests'. Select runs onSelect.
type stubDocument struct {
	state    mygo.DocumentState
	onSelect func()
}

func (d *stubDocument) Path() string              { return d.state.Path }
func (d *stubDocument) State() mygo.DocumentState { return d.state }
func (d *stubDocument) Close()                    {}
func (d *stubDocument) Select() {
	if d.onSelect != nil {
		d.onSelect()
	}
}
func (d *stubDocument) Rename(string) error                           { return nil }
func (d *stubDocument) Window() *mygo.Window                          { return nil }
func (d *stubDocument) OnStateChange(func(mygo.DocumentState)) func() { return func() {} }
