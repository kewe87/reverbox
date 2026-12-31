//go:build reverbox && !dot && !spot && !panel

package update

// realManifestKey is what the edition ships with; taken before init swaps it.
var realManifestKey = manifestKey

// The tests of every build sign their manifests with a throwaway key they set as releaseKey, so here
// manifests are checked against that one too. edition_reverbox_test.go checks the edition's own.
func init() { manifestKey = func() string { return releaseKey } }
