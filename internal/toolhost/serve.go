package toolhost

import (
	"encoding/json"
	"errors"
	"fmt"
)

var errApplicationClosed = errors.New("application closed")

// Serve runs one tool call on behalf of clientID and returns its result as
// JSON. The result is encoded where the call runs, before the live document
// it may refer to is handed back to other threads. A failed call returns the
// tool's error. root is the project folder the client was
// started in and codeRoot the checkout that holds its code, or empty.
func (h *Host) Serve(clientID, root, codeRoot, name string, payload json.RawMessage) (json.RawMessage, error) {
	var result json.RawMessage
	err := errApplicationClosed
	t, _ := toolNamed(name)
	h.env.Serve(t.offUI, func() {
		value, callErr := h.callIn(clientID, root, codeRoot, name, payload)
		if callErr != nil {
			err = callErr
			return
		}
		if result, err = json.Marshal(value); err != nil {
			err = fmt.Errorf("encode result: %w", err)
		}
	})
	return result, err
}
