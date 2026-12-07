package appwire

// bigWork3Hooks announce the hello words of the big-work3 lanes. Each lane
// appends its own hook from its own file (bigwork3_w<N>.go), so lanes built
// in parallel never edit one shared list.
var bigWork3Hooks []func(Hello, Engine) Hello

func withBigWork3Features(hello Hello, e Engine) Hello {
	for _, hook := range bigWork3Hooks {
		hello = hook(hello, e)
	}
	return hello
}
