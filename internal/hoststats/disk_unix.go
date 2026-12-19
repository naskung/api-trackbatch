//go:build linux || darwin

package hoststats

import "syscall"

func Disk(path string) (Usage, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return Usage{}, err
	}
	size := uint64(st.Bsize)
	return Usage{
		Total: st.Blocks * size,
		Used:  (st.Blocks - st.Bfree) * size,
		Free:  st.Bavail * size,
	}, nil
}
