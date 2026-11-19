package greet

// Message is plain Go source. Gecko consumes Go modules without translating
// them, so this file intentionally uses Go-style control syntax.
func Message() string {
	if true {
		return "hello"
	}
	return "unreachable"
}
