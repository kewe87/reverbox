package addonapi

// LevelSandbox1 ("sandbox1") is a device that reads what an add-on says about its isolation
// ("sandbox" in addon.json). A version that says it requires this, since an older device refuses a
// manifest with a key it does not know.
const LevelSandbox1 = "sandbox1"

// EnvSealed names the environment variable with the folder of an add-on's sealed program files, for one
// that has such a folder: it unpacks what it runs there when EnvPrepare is set, and only reads it
// otherwise.
const EnvSealed = "TECHO5_ADDON_SEALED"

// EnvPrepare is set for the run that unpacks into EnvSealed: the add-on does that and ends, with status
// 0 once everything is there. That run has no network and no socket of the device's.
const EnvPrepare = "TECHO5_ADDON_PREPARE"
