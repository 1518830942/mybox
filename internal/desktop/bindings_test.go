package desktop

import "testing"

// TestMyGoBindAllDoesNotPanic ensures every exported method on every MyGo-bound
// service facade has JSON-serializable parameters and return values.
func TestMyGoBindAllDoesNotPanic(t *testing.T) {
	BindAll(nil, nil, nil, nil, nil, nil, nil, NewWindowService(nil))
}
