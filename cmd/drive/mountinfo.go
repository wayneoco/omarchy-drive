package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type mountRecord struct {
	MountID              string // Kernel mount ID, also reported in /proc/self/fdinfo.
	Path, Source, FSType string
	Device, Root         string // Filesystem identity and mounted subtree for bind aliases.
	ReadOnly, Owned      bool
}

var mountInfoEscapes = strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
var mountInfoSource = regexp.MustCompile(`^omarchy-drive-(mount|write)-([0-9]+)-[0-9a-f]{32}$`)

func parseMountInfo(r io.Reader, uid int) ([]mountRecord, error) {
	var records []mountRecord
	user := strconv.Itoa(uid)
	scanner := bufio.NewScanner(r)
	scanner.Buffer(nil, 1024*1024)
	for scanner.Scan() {
		// Optional fields end at " - ". Only ASCII spaces delimit fields;
		// other Unicode whitespace can be part of a path.
		before, after, ok := strings.Cut(scanner.Text(), " - ")
		fields := strings.Split(before, " ")
		fs := strings.SplitN(after, " ", 3)
		if !ok || len(fields) < 6 || len(fs) != 3 || !filepath.IsAbs(fields[4]) || fields[5] == "" || fs[0] == "" || fs[2] == "" {
			return nil, fmt.Errorf("Invalid mount information at line %d", len(records)+1)
		}
		options := strings.Split(fields[5], ",")
		m := mountRecord{
			MountID:  fields[0],
			Path:     mountInfoEscapes.Replace(fields[4]),
			Device:   fields[2],
			Root:     mountInfoEscapes.Replace(fields[3]),
			Source:   mountInfoEscapes.Replace(fs[1]),
			FSType:   fs[0],
			ReadOnly: slices.Contains(options, "ro") && !slices.Contains(options, "rw"),
		}
		if fields[3] == "/" && m.FSType == "fuse.rclone" {
			match := mountInfoSource.FindStringSubmatch(m.Source)
			super := strings.Split(fs[2], ",")
			if match != nil && match[2] == user && slices.Contains(super, "user_id="+user) {
				switch match[1] {
				case "mount":
					m.Owned = m.ReadOnly
				case "write":
					m.Owned = slices.Contains(options, "rw") && !slices.Contains(options, "ro") &&
						slices.Contains(super, "rw") && !slices.Contains(super, "ro")
				}
			}
		}
		records = append(records, m)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return records, nil
}

func mountedFilesystems() ([]mountRecord, error) {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return parseMountInfo(f, os.Geteuid())
}

func checkMountOverlap(path string) error {
	records, err := mountedFilesystems()
	if err != nil {
		return err
	}
	return checkMountOverlapIn(path, records)
}

func checkMountOverlapIn(path string, records []mountRecord) error {
	var roots []string
	for _, m := range records {
		if m.Owned {
			roots = append(roots, strings.TrimSuffix(m.Path, "/")+"/")
		}
	}
	if len(roots) == 0 {
		return nil
	}
	overlap := errors.New("Local transfers cannot use a folder inside or containing an Omarchy Drive mount.")
	if !filepath.IsAbs(path) {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		path = cwd + "/" + path
	}
	// Resolve links before processing subsequent components (including ..).
	// A missing destination is fine, but a dangling link is not a missing leaf.
	resolved := "/"
	for _, part := range strings.Split(path, "/") {
		if part == "" || part == "." {
			continue
		}
		resolved = filepath.Join(resolved, part)
		// Stop before probing a mount or descending into it through an alias.
		for _, root := range roots {
			if strings.HasPrefix(resolved+"/", root) {
				return overlap
			}
		}
		info, err := os.Lstat(resolved)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			resolved, err = filepath.EvalSymlinks(resolved)
			if err != nil {
				return err
			}
		}
	}
	local := strings.TrimSuffix(resolved, "/") + "/"
	for _, root := range roots {
		if strings.HasPrefix(local, root) || strings.HasPrefix(root, local) {
			return overlap
		}
	}
	return nil
}
