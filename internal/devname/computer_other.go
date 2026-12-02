//go:build !darwin

package devname

func osComputerName() string  { return "" }
func osComputerModel() string { return "" }
