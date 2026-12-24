package sampling

import "golang.org/x/sys/unix"

// space is what statvfs says of a filesystem: its blocks of size bytes, and its inodes.
type space struct {
	size, blocks, free, available, files, filesFree int64
}

func spaceOf(path string) (space, error) {
	var found unix.Statfs_t
	if err := unix.Statfs(path, &found); err != nil {
		return space{}, err
	}
	size := int64(found.Frsize) //nolint:unconvert // its type differs from a processor to another
	if size == 0 {
		size = int64(found.Bsize) //nolint:unconvert // as above
	}
	return space{size, int64(found.Blocks), int64(found.Bfree), int64(found.Bavail), int64(found.Files), int64(found.Ffree)}, nil //nolint:gosec // a disk's
}
