package sandbox

// The system call numbers the filter names, for the three architectures a filter is built for. A
// Show's daemon is 32-bit ARM while the programs an add-on brings may be 64-bit, and the filter goes
// with a process across both, so one filter has to know both sets of numbers. amd64 is for the tests.
// The numbers are written out rather than taken from golang.org/x/sys/unix, which holds only the
// building architecture's; syscalls_*_test.go holds each table to it.

// audit architectures, linux/audit.h.
const (
	auditARM   uint32 = 0x40000028
	auditARM64 uint32 = 0xc00000b7
	auditAMD64 uint32 = 0xc000003e
)

// none marks a call an architecture does not have.
const none = -1

// sysnr is one call's numbers.
type sysnr struct{ arm, arm64, amd64 int }

var numbers = map[string]sysnr{
	"acct":              {51, 89, 163},
	"add_key":           {309, 217, 248},
	"adjtimex":          {124, 171, 159},
	"bpf":               {386, 280, 321},
	"chroot":            {61, 51, 161},
	"clock_adjtime":     {372, 266, 305},
	"clock_adjtime64":   {405, none, none},
	"clock_settime":     {262, 112, 227},
	"clock_settime64":   {404, none, none},
	"clone":             {120, 220, 56},
	"clone3":            {435, 435, 435},
	"delete_module":     {129, 106, 176},
	"fanotify_init":     {367, 262, 300},
	"finit_module":      {379, 273, 313},
	"fsconfig":          {431, 431, 431},
	"fsmount":           {432, 432, 432},
	"fsopen":            {430, 430, 430},
	"fspick":            {433, 433, 433},
	"init_module":       {128, 105, 175},
	"io_uring_enter":    {426, 426, 426},
	"io_uring_register": {427, 427, 427},
	"io_uring_setup":    {425, 425, 425},
	"ioctl":             {54, 29, 16},
	"ioperm":            {none, none, 173},
	"iopl":              {none, none, 172},
	"kcmp":              {378, 272, 312},
	"kexec_file_load":   {401, 294, 320},
	"kexec_load":        {347, 104, 246},
	"keyctl":            {311, 219, 250},
	"lookup_dcookie":    {249, 18, 212},
	"mbind":             {319, 235, 237},
	"migrate_pages":     {400, 238, 256},
	"mount":             {21, 40, 165},
	"mount_setattr":     {442, 442, 442},
	"move_mount":        {429, 429, 429},
	"move_pages":        {344, 239, 279},
	"name_to_handle_at": {370, 264, 303},
	"nfsservctl":        {169, 42, 180},
	"open_by_handle_at": {371, 265, 304},
	"open_tree":         {428, 428, 428},
	"perf_event_open":   {364, 241, 298},
	"personality":       {136, 92, 135},
	"pidfd_getfd":       {438, 438, 438},
	"pivot_root":        {218, 41, 155},
	"process_vm_readv":  {376, 270, 310},
	"process_vm_writev": {377, 271, 311},
	"ptrace":            {26, 117, 101},
	"quotactl":          {131, 60, 179},
	"reboot":            {88, 142, 169},
	"request_key":       {310, 218, 249},
	"set_mempolicy":     {321, 237, 238},
	"setdomainname":     {121, 162, 171},
	"sethostname":       {74, 161, 170},
	"setns":             {375, 268, 308},
	"settimeofday":      {79, 170, 164},
	"socket":            {281, 198, 41},
	"swapoff":           {115, 225, 168},
	"swapon":            {87, 224, 167},
	"syslog":            {103, 116, 103},
	"umount2":           {52, 39, 166},
	"unshare":           {337, 97, 272},
	"userfaultfd":       {388, 282, 323},
	"vhangup":           {111, 58, 153},
}

func (s sysnr) on(arch uint32) int {
	switch arch {
	case auditARM:
		return s.arm
	case auditARM64:
		return s.arm64
	case auditAMD64:
		return s.amd64
	}
	return none
}
