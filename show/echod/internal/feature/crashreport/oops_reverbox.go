//go:build reverbox && !dot && !spot && !panel

package crashreport

// The Reverbox Shows restart on a kernel fault: their kernels carry on after an oops by themselves. The
// Echo 2nd gen's kernel is built to panic already.
const rebootOnOops = true
