package privatemap

import "syscall"

// diskFree returns the bytes available to unprivileged writers on the filesystem holding dir.
func diskFree(dir string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	// #nosec G115 -- Bsize is a positive block size; Bavail never exceeds the block count
	return st.Bavail * uint64(st.Bsize), nil
}
