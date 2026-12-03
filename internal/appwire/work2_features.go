package appwire

// withWork2Features adds the hello words of the work lane's organization
// project methods (project.agent_pause, …), each served through an
// organization connection.
func withWork2Features(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryOrg); !ok {
		return hello
	}
	for _, f := range work2Features {
		hello = withFeature(hello, f)
	}
	return hello
}

// work2Features are announced together; each file adds its own.
var work2Features []string
