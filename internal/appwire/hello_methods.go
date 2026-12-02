package appwire

import (
	"maps"
	"slices"
)

// FeatureHelloMethods names a hello that lists Methods: the desk reads which
// request methods the running engine answers from the handshake instead of
// a hard-coded list.
const FeatureHelloMethods = "hello.methods"

func methodNames() []string {
	return slices.Sorted(maps.Keys(methods))
}
