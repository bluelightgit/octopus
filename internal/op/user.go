package op

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/bluelightgit/octopus/internal/db"
	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/utils/log"
	"gorm.io/gorm"
)

const initialPasswordFile = "data/initial-admin-password"

var (
	userMu      sync.RWMutex
	userCache   model.User
	userVersion uint64
)

func UserInit() error {
	userMu.Lock()
	defer userMu.Unlock()
	var user model.User
	err := db.GetDB().First(&user).Error
	if err == nil {
		userCache = user
		userVersion++
		return nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("read administrator: %w", err)
	}
	pw, supplied := os.LookupEnv("OCTOPUS_INITIAL_ADMIN_PASSWORD")
	if !supplied {
		pw = rand.Text()
	}
	if len(strings.TrimSpace(pw)) < 12 || len(pw) > 72 {
		return errors.New("OCTOPUS_INITIAL_ADMIN_PASSWORD must contain 12–72 bytes")
	}
	user = model.User{Username: "admin", Password: pw}
	if err := user.HashPassword(); err != nil {
		return err
	}
	// Never overwrite an existing file or follow a symlink during bootstrap.
	if !supplied {
		if err := os.MkdirAll("data", 0700); err != nil {
			return err
		}
		f, err := os.OpenFile(initialPasswordFile, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if err != nil {
			return fmt.Errorf("create initial password file: %w", err)
		}
		_, writeErr := f.WriteString(pw + "\n")
		if err := errors.Join(writeErr, f.Close()); err != nil {
			_ = os.Remove(initialPasswordFile)
			return err
		}
	}
	if err := db.GetDB().Create(&user).Error; err != nil {
		if !supplied {
			_ = os.Remove(initialPasswordFile)
		}
		return err
	}
	if !supplied {
		log.Infof("Initial admin password saved to %s. Change it after sign-in.", initialPasswordFile)
	}
	userCache = user
	userVersion++
	return nil
}

func UserChangePassword(oldPassword, newPassword string) error {
	userMu.Lock()
	defer userMu.Unlock()
	if err := userCache.ComparePassword(oldPassword); err != nil {
		return errors.New("incorrect old password")
	}
	if len(strings.TrimSpace(newPassword)) < 12 || len(newPassword) > 72 || newPassword == oldPassword {
		return errors.New("choose a different password of 12–72 bytes")
	}
	next := userCache
	next.Password = newPassword
	if err := next.HashPassword(); err != nil {
		return err
	}
	result := db.GetDB().Model(&next).Update("password", next.Password)
	if result.Error != nil || result.RowsAffected != 1 {
		return errors.New("password update failed")
	}
	userCache = next
	userVersion++
	if err := os.Remove(initialPasswordFile); err != nil && !os.IsNotExist(err) {
		log.Warnf("Could not remove the obsolete initial password file")
	}
	return nil
}

func UserChangeUsername(newUsername string) error {
	userMu.Lock()
	defer userMu.Unlock()
	newUsername = strings.TrimSpace(newUsername)
	if newUsername == "" || userCache.Username == newUsername {
		return errors.New("choose a different non-empty username")
	}
	next := userCache
	result := db.GetDB().Model(&next).Update("username", newUsername)
	if result.Error != nil || result.RowsAffected != 1 {
		return errors.New("username update failed")
	}
	userCache.Username = newUsername
	userVersion++
	return nil
}

// Authenticate against one immutable snapshot. A concurrent account change
// invalidates this version even if bcrypt returns after the change.
func UserVerify(username, password string) (uint64, error) {
	userMu.RLock()
	user, version := userCache, userVersion
	userMu.RUnlock()
	if err := user.ComparePassword(password); err != nil || username != user.Username {
		return 0, errors.New("invalid credentials")
	}
	return version, nil
}

func UserVersion() uint64 {
	userMu.RLock()
	defer userMu.RUnlock()
	return userVersion
}
