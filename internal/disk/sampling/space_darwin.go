package sampling

import "golang.org/x/sys/unix"

// space is what statvfs says of a filesystem: its blocks of size bytes, and its inodes.
type space struct {
	size, blocks, free, available, files, filesFree int64
}

// spaceOf is for the development machine: the server runs Linux.
func spaceOf(path string) (space, error) {
	var found unix.Statfs_t
	if err := unix.Statfs(path, &found); err != nil {
		return space{}, err
	}
	return space{int64(found.Bsize), int64(found.Blocks), int64(found.Bfree), int64(found.Bavail), int64(found.Files), int64(found.Ffree)}, nil //nolint:gosec // a disk's
}
