//go:build windows

package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

// classesRoot is where a per-user file association lives. HKCU means no
// administrator rights and no effect on other accounts on the machine.
const classesRoot = `Software\Classes`

// selfPath is the absolute path of the running binary — the command Windows will
// invoke, so it must be resolved rather than taken from argv.
func selfPath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return filepath.Abs(exe)
}

// notifyShell tells Explorer the association table changed, so the "Open with"
// list is right immediately instead of after the next sign-in. Best-effort: the
// registration is already written by this point, and a stale shell cache is a
// cosmetic delay, not a failure.
func notifyShell() {
	const shcneAssocChanged = 0x08000000
	const shcnfIdList = 0x0000
	shell32 := syscall.NewLazyDLL("shell32.dll")
	_, _, _ = shell32.NewProc("SHChangeNotify").Call(shcneAssocChanged, shcnfIdList, 0, 0)
}

// removeRegistration deletes Nib's values from the shared OpenWithProgids keys and then the keys Nib owns,
// for every type any Nib ever registered. A value or key that is not there is not an error. It reports whether
// anything that was there could not be removed.
func removeRegistration(values []regEntry, keys []string) (failed bool) {
	// Remove only our own values from the shared OpenWithProgids keys — each key
	// belongs to its extension and carries every other app's registration.
	for _, v := range values {
		k, err := registry.OpenKey(registry.CURRENT_USER, classesRoot+`\`+v.Path, registry.SET_VALUE)
		if err != nil {
			continue
		}
		if err := k.DeleteValue(v.Name); err != nil && !errors.Is(err, registry.ErrNotExist) {
			fmt.Fprintf(os.Stderr, "nib: could not remove the %s association: %v\n", v.Path, err)
			failed = true
		}
		k.Close()
	}
	// Deepest first, so each key is empty when it is deleted.
	for _, path := range keys {
		err := registry.DeleteKey(registry.CURRENT_USER, classesRoot+`\`+path)
		if err != nil && !errors.Is(err, registry.ErrNotExist) && !errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintf(os.Stderr, "nib: could not remove %s: %v\n", path, err)
			failed = true
		}
	}
	return failed
}

func cmdRegister(args []string) int {
	if len(args) > 0 {
		fmt.Fprintln(os.Stderr, "nib register: takes no arguments")
		return 1
	}
	exe, err := selfPath()
	if err != nil {
		fmt.Fprintf(os.Stderr, "nib: could not resolve this program's path: %v\n", err)
		return 1
	}
	removeValues, removeKeys, write := registerPlan(exe)
	// An older Nib registered every format it converts (ADR-215); take those back first, so only what this one
	// offers is left (ADR-249).
	if removeRegistration(removeValues, removeKeys) {
		return 1
	}
	for _, e := range write {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, classesRoot+`\`+e.Path, registry.SET_VALUE)
		if err != nil {
			fmt.Fprintf(os.Stderr, "nib: could not write %s: %v\n", e.Path, err)
			return 1
		}
		err = k.SetStringValue(e.Name, e.Value)
		k.Close()
		if err != nil {
			fmt.Fprintf(os.Stderr, "nib: could not set %s\\%s: %v\n", e.Path, e.Name, err)
			return 1
		}
	}
	notifyShell()
	fmt.Println("Nib is now offered for PDF, EPUB and Markdown files in Explorer's \"Open with\" menu.")
	fmt.Println("Windows reserves the default handler for you to choose: right-click a file →")
	fmt.Println("Open with → Choose another app → Nib, and tick \"Always use this app\".")
	fmt.Println("Registered for " + exe)
	return 0
}

func cmdUnregister(args []string) int {
	if len(args) > 0 {
		fmt.Fprintln(os.Stderr, "nib unregister: takes no arguments")
		return 1
	}
	exe, err := selfPath()
	if err != nil {
		fmt.Fprintf(os.Stderr, "nib: could not resolve this program's path: %v\n", err)
		return 1
	}
	failed := removeRegistration(sharedValues(), ownedKeys(exe))
	notifyShell()
	if failed {
		return 1
	}
	fmt.Println("Nib is no longer offered in Explorer.")
	return 0
}
