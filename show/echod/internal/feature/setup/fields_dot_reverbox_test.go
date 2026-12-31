//go:build dot && reverbox

package setup

// minPasswordFields is how many password fields the page draws at least, for the tests that go through
// them. A Dot has no screen's cards, and the Reverbox edition no answering without Home Assistant
// (brain, realtime): what is left is Music Assistant's token, the add-ons' and the cameras'.
const minPasswordFields = 3
