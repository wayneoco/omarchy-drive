package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

type versionListing struct {
	Entries []versionEntry `json:"entries"`
	Bytes   int64          `json:"bytes"`
	Skipped int            `json:"skipped"`
}

type versionReview struct {
	Text        string `json:"text"`
	Fingerprint string `json:"fingerprint"`
}

var errVersionChanged = errors.New("Version history or destination changed. Reopen Versions and preview again.")

// Bind confirmation to the worker's current mapping, archive metadata and
// destination identity without round-tripping device/inode numbers through JS.
func reviewVersions(j *mapping, side string, entries []versionEntry, plan *restorePlan, days string) (versionReview, error) {
	data, err := json.Marshal([]any{j, side, entries, plan, days})
	if err != nil {
		return versionReview{}, err
	}
	var text strings.Builder
	label := "Local history"
	if side == "remote" {
		label = j.Account.Name + ": remote history"
	}
	fmt.Fprintf(&text, "%s · %s\n", label, j.Local)
	for _, entry := range entries {
		fmt.Fprintf(&text, "\n%q\n%d bytes\n", entry.Path, entry.Size)
	}
	if plan != nil {
		fmt.Fprintf(&text, "\nRestore a copy to:\n%q", plan.Destination)
	}
	return versionReview{Text: text.String(), Fingerprint: fmt.Sprintf("%x", sha256.Sum256(data))}, nil
}

func versionRequest(action string, args []string) (any, error) {
	if len(args) < 2 || (args[1] != "local" && args[1] != "remote") {
		return nil, errors.New("Choose a version archive.")
	}
	id, side := args[0], args[1]
	var result any
	err := withWorkerLock(func(s *workerState) error {
		if s.hasTransfer() {
			return errors.New("Resolve the interrupted transfer before opening Versions.")
		}
		j := s.find(id)
		if j == nil {
			return errStaleMapping
		}
		if side == "remote" && action != "versions" {
			if err := checkWritableConflict(j.Account); err != nil {
				return err
			}
		}
		entries, err := listVersions(s, j, side)
		if err != nil {
			return err
		}
		switch action {
		case "versions":
			listing := versionListing{Entries: []versionEntry{}}
			for _, entry := range entries {
				if entry.Size < 0 {
					listing.Skipped++
					continue
				}
				listing.Entries = append(listing.Entries, entry)
				listing.Bytes += entry.Size
			}
			result = listing
		case "preview-cleanup", "cleanup":
			result, err = cleanupVersions(s, j, entries, action, args)
			return err
		case "preview-restore", "restore":
			if action == "preview-restore" && len(args) != 4 || action == "restore" && len(args) != 5 {
				return errVersionChanged
			}
			var entry versionEntry
			if decodeStrict([]byte(args[2]), &entry) != nil || entry.Size < 0 || !slices.Contains(entries, entry) {
				return errVersionChanged
			}
			plan, err := planRestore(s, entry, args[3])
			if err != nil {
				return err
			}
			review, err := reviewVersions(j, side, []versionEntry{entry}, &plan, "")
			if err != nil {
				return err
			}
			if action == "preview-restore" {
				result = review
				return nil
			}
			if review.Fingerprint != args[4] {
				return errVersionChanged
			}
			if err := restoreCopy(s, j, side, entry, plan); err != nil {
				return err
			}
			result = "Restored a copy to:\n" + plan.Destination + "\n\nThe archived version and synced folders were not changed."
		default:
			return errors.New("Unknown version operation")
		}
		return nil
	})
	return result, err
}
