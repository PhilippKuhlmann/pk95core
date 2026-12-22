package apps

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"pk95core/internal/catalog"
	"pk95core/internal/docker"
)

// Volumes are packed and unpacked by a helper container without network. It runs Core's own image: that is
// always there, and its GNU tar keeps extended attributes and ACLs (the Windows permissions of PK95 AD and
// File), which the tar of BusyBox leaves out without a word.

// tarFlags sets $x to what this tar needs to keep everything of a file. Outside of a container Core packs with
// a plain Alpine, whose tar knows none of it.
const tarFlags = `x=; if tar --version 2>/dev/null | grep -q GNU; then x='--numeric-owner --acls --xattrs --xattrs-include=*'; fi
`

func (s *Service) packer(ctx context.Context) string {
	if c, err := s.coreContainer(ctx); err == nil && c != nil && c.Image != "" {
		return c.Image
	}
	return s.cfg.HelperImage
}

// pack writes one volume into a file of dir.
func (s *Service) pack(ctx context.Context, def *catalog.App, v catalog.Volume, dir, file string) error {
	// for the owner and the group only: the files hold databases, tokens and keys
	script := tarFlags + "umask 027 && tar czf " + quote("/backups/"+file) + " $x " + quote("--exclude=./"+leftovers)
	inside := strings.TrimRight(v.Target, "/") + "/"
	for _, bind := range def.Binds { // a folder of the host does not belong to the volume
		if rest, ok := strings.CutPrefix(bind.Target, inside); ok {
			script += " " + quote("--exclude=./"+rest)
		}
	}
	// Core itself may not be root: the file gets the owner of the folder
	script += " -C /source . && chown \"$(stat -c %u:%g /backups)\" " + quote("/backups/"+file)
	exit, output, err := s.docker.Run(ctx, s.packer(ctx), []string{"sh", "-c", script}, []docker.M{
		{"Type": "volume", "Source": def.Volume(v.Name), "Target": "/source", "ReadOnly": true},
		{"Type": "bind", "Source": dir, "Target": "/backups"},
	}, time.Hour, "none")
	if err == nil && exit != 0 {
		err = fmt.Errorf("tar für Volume %s endete mit Code %d: %s", v.Name, exit, output)
	}
	return err
}

// leftovers are the folders replaceScript works with inside of a volume.
const leftovers = ".pk95-*"

// replaceScript replaces the content of volumes with that of archives. Everything is unpacked beside the present
// data first, so a broken archive or a full disk changes nothing; the exchange itself only renames. It may be
// cut off anywhere: "undo" always leads back to the data from before.
//
//	.pk95-new       what is being unpacked
//	.pk95-old       the present data on its way out; the volume may still hold a part of it
//	.pk95-previous  all of the present data; the volume holds only new things
//	.pk95-trash     no longer needed
//
// Arguments: pairs of volume and archive. MODE is "replace"; "force", which unpacks over the emptied volume when
// there is no room for both; or "undo". Ends with 3 when the data is as before, with 4 when it is not.
const replaceScript = tarFlags + `V=${V:-/volumes}; B=${B:-/backups}
empty() { [ -z "$(find "$1" -mindepth 1 -maxdepth 1 ! -name '.pk95-*' | head -n 1)" ]; }
move() { find "$1" -mindepth 1 -maxdepth 1 ! -name '.pk95-*' -exec mv {} "$2/" \; && empty "$1"; }
clear() { find "$1" -mindepth 1 -maxdepth 1 ! -name '.pk95-*' -exec rm -rf {} + && empty "$1"; }
attributes() { tar cf - $x --no-recursion -C "$1" . | tar xpf - $x -C "$2"; }
undo() {
  rm -rf "$1/.pk95-new" "$1/.pk95-trash" || return 1
  if [ -d "$1/.pk95-previous" ]; then
    clear "$1" && mv "$1/.pk95-previous" "$1/.pk95-old" || return 1
  fi
  if [ -d "$1/.pk95-old" ]; then
    move "$1/.pk95-old" "$1" && attributes "$1/.pk95-old" "$1" && rmdir "$1/.pk95-old" || return 1
  fi
}
unpack() { mkdir "$1/.pk95-new" && tar xzpf "$2" $x -C "$1/.pk95-new"; }
exchange() {
  mkdir "$1/.pk95-old" && attributes "$1" "$1/.pk95-old" && move "$1" "$1/.pk95-old" &&
    mv "$1/.pk95-old" "$1/.pk95-previous" &&
    move "$1/.pk95-new" "$1" && attributes "$1/.pk95-new" "$1" && rmdir "$1/.pk95-new"
}
finish() { mv "$1/.pk95-previous" "$1/.pk95-trash" && rm -rf "$1/.pk95-trash"; }
over() { tar tzf "$2" >/dev/null && clear "$1" && tar xzpf "$2" $x -C "$1"; }
each() { # runs a function for every pair
  job=$1; shift
  while [ $# -gt 0 ]; do $job "$V/$1" "$B/$2" || return 1; shift 2; done
}
back() { each undo "$@" && exit 3; echo "Die vorigen Daten ließen sich nicht zurücklegen."; exit 4; }
each undo "$@" || { echo "Reste einer früheren Wiederherstellung ließen sich nicht aufräumen."; exit 4; }
[ "$MODE" != undo ] || exit 0
if ! each unpack "$@"; then
  [ "$MODE" = force ] || back "$@"
  echo "Kein Platz für beide Stände, ersetze die Daten direkt."
  each undo "$@" && each over "$@" || exit 4
  exit 0
fi
each exchange "$@" || back "$@"
each finish "$@" || true
`

// errHalf says that a volume holds neither the old nor the new data completely: the app must not start with it.
var errHalf = errors.New("Die Daten der App sind unvollständig, sie bleibt gestoppt. Bitte noch einmal eine Sicherung wiederherstellen.")

// replace puts the files of a backup in place of the data of an app, whose container must stand still. force is
// for data that is worth nothing any more: the way back from a failed update.
func (s *Service) replace(ctx context.Context, def *catalog.App, b *Backup, force bool) error {
	mode := "replace"
	if force {
		mode = "force"
	}
	mounts, args := []docker.M{}, ""
	for i, volume := range sortedKeys(b.Files) {
		dir := fmt.Sprintf("%d", i) // files of one backup may lie in different folders
		mounts = append(mounts,
			docker.M{"Type": "volume", "Source": def.Volume(volume), "Target": "/volumes/" + volume},
			docker.M{"Type": "bind", "Source": filepath.Dir(b.Files[volume]), "Target": "/backups/" + dir, "ReadOnly": true})
		args += " " + quote(volume) + " " + quote(dir+"/"+filepath.Base(b.Files[volume]))
	}
	run := func(mode string) (int, string, error) {
		return s.docker.Run(ctx, s.packer(ctx), []string{"sh", "-c", "MODE=" + mode + "; set --" + args + "\n" + replaceScript}, mounts, time.Hour, "none")
	}
	exit, output, err := run(mode)
	if err != nil { // cut off somewhere, for example by the time limit
		if back, _, uerr := run("undo"); uerr != nil || back != 0 {
			return errors.Join(err, errHalf)
		}
		return err
	}
	if strings.Contains(output, "No space left on device") {
		output = "Der Platz auf der Platte reicht nicht für die Sicherung neben den jetzigen Daten."
	}
	switch exit {
	case 0:
		return nil
	case 3:
		return fmt.Errorf("%s Die Daten der App sind unverändert.", strings.TrimSpace(output))
	}
	return errors.Join(fmt.Errorf("Code %d: %s", exit, output), errHalf)
}

// withPermissions says whether an archive holds extended attributes. Backups made before Core 2.0.3 do not.
func withPermissions(file string) (bool, error) {
	f, err := os.Open(file)
	if err != nil {
		return false, err
	}
	defer f.Close()
	unzipped, err := gzip.NewReader(f)
	if err != nil {
		return false, err
	}
	for r := tar.NewReader(unzipped); ; {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		for key := range h.PAXRecords {
			if strings.HasPrefix(key, "SCHILY.xattr.") {
				return true, nil
			}
		}
	}
}
