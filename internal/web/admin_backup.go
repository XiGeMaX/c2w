package web

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/zhenbo/duty-attendance/internal/auth"
)

const (
	maxRestoreBackupBytes = 32 << 20
	multipartMemoryLimit  = 1 << 20
)

func (s *Server) handleAdminBackupDownload(w http.ResponseWriter, r *http.Request) {
	session, _ := currentSession(r.Context())
	if err := s.prepareAdminForm(w, r, session); err != nil {
		s.renderError(w, r, http.StatusBadRequest, err.Error())
		return
	}

	file, err := os.CreateTemp("", "c2w-backup-*.db")
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	backupPath := file.Name()
	if err := file.Close(); err != nil {
		_ = os.Remove(backupPath)
		internalError(s.logger, w, r, err)
		return
	}
	if err := os.Remove(backupPath); err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	defer os.Remove(backupPath)

	if err := s.store.Backup(r.Context(), backupPath); err != nil {
		internalError(s.logger, w, r, err)
		return
	}

	backupFile, err := os.Open(backupPath)
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	defer backupFile.Close()

	info, err := backupFile.Stat()
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}

	filename := fmt.Sprintf(
		"c2w-backup-%s.db",
		s.now().Format("20060102-150405"),
	)
	w.Header().Set("Content-Type", "application/vnd.sqlite3")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, backupFile); err != nil {
		s.logger.WarnContext(r.Context(), "streaming backup failed", "error", err)
	}
}

func (s *Server) handleAdminDataRestore(w http.ResponseWriter, r *http.Request) {
	session, _ := currentSession(r.Context())
	r.Body = http.MaxBytesReader(
		w,
		r.Body,
		maxRestoreBackupBytes+(2<<20),
	)
	if err := r.ParseMultipartForm(multipartMemoryLimit); err != nil {
		s.renderError(w, r, http.StatusRequestEntityTooLarge, "备份文件不能超过 32 MB")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if err := validateSameOrigin(r); err != nil {
		s.renderError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if !s.verifySessionCSRF(r, session) {
		s.renderError(w, r, http.StatusBadRequest, "页面已过期，请刷新后重试")
		return
	}

	account, err := s.store.AdminAccount(r.Context())
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	valid, err := auth.VerifyPassword(r.FormValue("current_password"), account.PasswordHash)
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	if !valid {
		s.renderError(w, r, http.StatusUnauthorized, "当前密码不正确")
		return
	}
	if r.FormValue("restore_confirmed") != "1" {
		s.renderError(w, r, http.StatusUnprocessableEntity, "请确认已了解恢复操作的影响")
		return
	}

	uploaded, header, err := r.FormFile("backup_file")
	if err != nil {
		s.renderError(w, r, http.StatusUnprocessableEntity, "请选择有效的数据库备份文件")
		return
	}
	defer uploaded.Close()
	if header.Size > maxRestoreBackupBytes {
		s.renderError(w, r, http.StatusRequestEntityTooLarge, "备份文件不能超过 32 MB")
		return
	}

	temp, err := os.CreateTemp("", "c2w-restore-*.db")
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	restorePath := temp.Name()
	defer os.Remove(restorePath)

	written, copyErr := io.Copy(
		temp,
		io.LimitReader(uploaded, maxRestoreBackupBytes+1),
	)
	closeErr := temp.Close()
	switch {
	case copyErr != nil:
		internalError(s.logger, w, r, copyErr)
		return
	case closeErr != nil:
		internalError(s.logger, w, r, closeErr)
		return
	case written > maxRestoreBackupBytes:
		s.renderError(w, r, http.StatusRequestEntityTooLarge, "备份文件不能超过 32 MB")
		return
	case written == 0:
		s.renderError(w, r, http.StatusUnprocessableEntity, "备份文件为空")
		return
	}

	safetyPath, err := s.createSafetyBackup(r)
	if err != nil {
		internalError(s.logger, w, r, err)
		return
	}
	if err := s.store.Restore(r.Context(), restorePath); err != nil {
		s.logger.WarnContext(
			r.Context(),
			"restoring database snapshot failed",
			"error",
			err,
			"safety_backup",
			safetyPath,
		)
		s.renderError(
			w,
			r,
			http.StatusUnprocessableEntity,
			"无法恢复：备份文件无效、损坏或版本不兼容",
		)
		return
	}

	s.logger.InfoContext(
		r.Context(),
		"database restored from administrator upload",
		"safety_backup",
		safetyPath,
	)
	s.clearSessionCookie(w)
	http.Redirect(w, r, "/admin/login?notice=data_restored", http.StatusSeeOther)
}

func (s *Server) createSafetyBackup(r *http.Request) (string, error) {
	databasePath := strings.TrimSpace(s.config.DatabasePath)
	if databasePath == "" || databasePath == ":memory:" {
		return "", errors.New("database path is not available for safety backup")
	}

	backupDir := filepath.Join(filepath.Dir(databasePath), "backups")
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return "", fmt.Errorf("creating safety backup directory: %w", err)
	}
	temp, err := os.CreateTemp(backupDir, "pre-restore-*.db")
	if err != nil {
		return "", fmt.Errorf("reserving safety backup path: %w", err)
	}
	path := temp.Name()
	if err := temp.Close(); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("closing safety backup placeholder: %w", err)
	}
	if err := os.Remove(path); err != nil {
		return "", fmt.Errorf("preparing safety backup path: %w", err)
	}
	if err := s.store.Backup(r.Context(), path); err != nil {
		return "", fmt.Errorf("creating pre-restore safety backup: %w", err)
	}
	return path, nil
}
