//go:build !linux && !darwin && !windows

package main

// orgLocalHomeIdentity is "" where the desk's folder identity is not read the
// same way: the window then keys the home by its path alone.
func orgLocalHomeIdentity(string) string { return "" }
