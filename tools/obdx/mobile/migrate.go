// migrate.go: moves a vehicle's data from a folder made before vehicles were told apart by VIN (db, db-<dialect>, for example
// db-mazda-nc) into the vehicle's own folder, db-<last 6 of the VIN>. It COPIES: the old folder stays, listed on the vehicle as
// LegacyFolder, until the person confirms the copy (ConfirmMigration, or by deleting the folder in Databases). Nothing is moved
// in place, and nothing is claimed that could belong to another vehicle: an old folder is given to a new vehicle only when no
// other vehicle in the garage shares its OBD_dialect. It never runs while a recorder holds the folder: the app calls
// MigrateFolders before a start, and register calls claimLegacy before the engine for that vehicle exists. The data itself lives
// in the app's private files on the phone, never in the repository; tests use temporary folders.
package mobile

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"obdx/dialect"
)

// legacyDefault is the dialect whose data was kept in plain "db" before the folders were renamed per vehicle (the 2013 Prius v). It is a fact
// about old folders only: nothing chooses a dialect by default any more.
const legacyDefault = "prius-v"

// isLegacyName says whether a folder name is one a vehicle's data had before the VIN folders: "db" or "db-<dialect id>".
func isLegacyName(name string) bool {
	if name == "db" {
		return true
	}
	if id, ok := strings.CutPrefix(name, "db-"); ok {
		_, err := dialect.Get(id)
		return err == nil && id != ""
	}
	return false
}

// claimLegacy gives vehicles[i] a copy of the old folder of its dialect, when there is one that nobody has and no other vehicle
// shares the dialect. Errors leave the vehicle on its own (empty) folder; they are not fatal to a start.
func claimLegacy(dir string, vehicles []Vehicle, i int) {
	v := &vehicles[i]
	if v.Dialect == "" || !v.Matched {
		return
	}
	// The default dialect's data was kept in "db" at first and in "db-<id>" after the folders were renamed per dialect (the 2013 Prius v's
	// is db-prius-v on the phone), so both names are candidates; the first that exists is the one.
	old := ""
	for _, name := range []string{DBFolder(v.Dialect), "db-" + v.Dialect} {
		if st, err := os.Stat(filepath.Join(dir, name)); err == nil && st.IsDir() && countFiles(filepath.Join(dir, name)) > 0 {
			old = name
			break
		}
	}
	if old == "" {
		return
	}
	for j, o := range vehicles {
		if j == i {
			continue
		}
		if o.Folder == old || o.LegacyFolder == old || (o.Dialect == v.Dialect && o.Matched) {
			return
		}
	}
	_ = copyOver(dir, v, old)
}

// copyOver copies dir/old to the vehicle's own folder and, only when the copy is complete, points the vehicle at it. It does nothing
// (and says why) when the vehicle's own folder already holds files, so a copy never lands on top of data.
func copyOver(dir string, v *Vehicle, old string) error {
	dst := vinFolder(v.VIN)
	if old == dst {
		return nil
	}
	if n := countFiles(filepath.Join(dir, dst)); n > 0 {
		return fmt.Errorf("%s already holds %d files; not copying %s onto it", dst, n, old)
	}
	tmp := filepath.Join(dir, dst+".copying")
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	if err := copyTree(filepath.Join(dir, old), tmp); err != nil {
		os.RemoveAll(tmp)
		return err
	}
	if err := os.RemoveAll(filepath.Join(dir, dst)); err != nil { // an empty folder from an earlier start
		os.RemoveAll(tmp)
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, dst)); err != nil {
		os.RemoveAll(tmp)
		return err
	}
	v.Folder, v.LegacyFolder = dst, old
	return nil
}

// MigrateFolders copies every vehicle still on a pre-VIN folder onto its own folder and returns one line per vehicle it changed
// or could not change (for the app's log). Call it when no recorder is running.
func MigrateFolders(dir string) (string, error) {
	vehicles, err := loadGarage(dir)
	if err != nil {
		return "", err
	}
	var say strings.Builder
	changed := false
	for i := range vehicles {
		v := &vehicles[i]
		if !isLegacyName(v.Folder) || v.Folder == vinFolder(v.VIN) {
			continue
		}
		old := v.Folder
		if err := copyOver(dir, v, old); err != nil {
			fmt.Fprintf(&say, "%s: folder %s not copied: %v\n", v.VIN, old, err)
			continue
		}
		changed = true
		fmt.Fprintf(&say, "%s: data copied from %s to %s; %s is kept until you confirm\n", v.VIN, old, v.Folder, old)
	}
	if changed {
		if err := saveGarage(dir, vehicles); err != nil {
			return say.String(), err
		}
	}
	return say.String(), nil
}

// ConfirmMigration deletes the old folder kept for the vehicle with this VIN: the person has looked at the copy and agrees.
func ConfirmMigration(dir, vin string) error {
	vehicles, err := loadGarage(dir)
	if err != nil {
		return err
	}
	for i := range vehicles {
		v := &vehicles[i]
		if vin == "" || v.VIN != vin {
			continue
		}
		old := v.LegacyFolder
		if old == "" {
			return errors.New("no old folder is kept for this vehicle")
		}
		if !isLegacyName(old) || old == v.Folder {
			return fmt.Errorf("refusing to delete %q", old) // never a folder in use, never a name that is not a pre-VIN one
		}
		if err := os.RemoveAll(filepath.Join(dir, old)); err != nil {
			return err
		}
		v.LegacyFolder = ""
		return saveGarage(dir, vehicles)
	}
	return errors.New("no vehicle with that VIN")
}

func countFiles(dir string) int {
	n := 0
	filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

// copyTree copies src to dst (files and folders) and checks that every file arrived with the same size.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		to := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.Create(to)
		if err != nil {
			return err
		}
		n, err := io.Copy(out, in)
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
		if st, err := os.Stat(p); err != nil || st.Size() != n {
			return fmt.Errorf("copy of %s is not the same size", p)
		}
		return nil
	})
}
