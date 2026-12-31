//go:build reverbox && !dot && !spot && !panel

package crashreport

// wantRestart is what this build is to do on a kernel fault, said apart from the code under test.
const wantRestart = true
