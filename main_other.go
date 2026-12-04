//go:build !windows

package main

import (
	"fmt"
	"os"
)

// На інших операційних системах програма не працює: Power Mode є функцією Windows 11.
func main() {
	fmt.Fprintln(os.Stderr, "Power Mode Switch працює лише в Windows 11 x64. Зберіть програму з GOOS=windows.")
	os.Exit(1)
}
