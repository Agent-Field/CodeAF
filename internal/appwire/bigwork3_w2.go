package appwire

// Hello words of big-work3 lane w2. Add a line to the hook below for each
// new word, keyed on the interface the engine must implement.
func init() {
	bigWork3Hooks = append(bigWork3Hooks, func(hello Hello, e Engine) Hello {
		return hello
	})
}
