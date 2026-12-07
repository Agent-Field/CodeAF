package appwire

import (
	"maps"
	"slices"
	"sync"
)

// FeatureHelloMethods names a hello that lists Methods: the desk reads which
// request methods the running engine answers from the handshake instead of
// a hard-coded list.
const FeatureHelloMethods = "hello.methods"

// methodNames reads the registry after init has registered every method.
// The result stays private to the handshake, which only marshals it.
var methodNames = sync.OnceValue(func() []string {
	return slices.Sorted(maps.Keys(methods))
})
