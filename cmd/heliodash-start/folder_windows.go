// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/gorbyo/heliodash/internal/launcher"
	"golang.org/x/sys/windows"
)

// Access rights in the security descriptor definition language of Windows: SY
// is the system, BA the administrators, LS the account of the service and BU
// the users of the computer. The configuration and the backups have passwords,
// so the users see the names in the folder but open the address file only.
const (
	folderRights  = "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1301bf;;;LS)(A;;0x1200a9;;;BU)"
	addressRights = "D:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;0x1301bf;;;LS)(A;;FR;;;BU)"
)

// secureFolder makes the data folder and gives it and the address file their
// rights. Any user may create a folder beside it, so one that another user
// made before is refused.
func secureFolder(data string) error {
	if _, err := os.Lstat(data); err == nil {
		if err := checkOwner(data); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(data, 0o700); err != nil {
		return err
	}
	if err := setRights(data, folderRights); err != nil {
		return err
	}
	address := filepath.Join(data, launcher.AddressName)
	file, err := os.OpenFile(address, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return setRights(address, addressRights)
}

func checkOwner(path string) error {
	descriptor, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := descriptor.Owner()
	if err != nil {
		return err
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	if owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) || owner.IsWellKnown(windows.WinLocalSystemSid) || owner.Equals(user.User.Sid) {
		return nil
	}
	return fmt.Errorf("%s belongs to another user; rename or delete it", path)
}

// setRights replaces the rights of a path, those it inherits too, and makes the
// administrators its owner.
func setRights(path, rights string) error {
	descriptor, err := windows.SecurityDescriptorFromString(rights)
	if err != nil {
		return err
	}
	list, _, err := descriptor.DACL()
	if err != nil {
		return err
	}
	administrators, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return err
	}
	const what = windows.OWNER_SECURITY_INFORMATION | windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, what, administrators, nil, list, nil); err != nil {
		return errors.Join(errors.New("access rights of "+path), err)
	}
	return nil
}
