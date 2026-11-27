package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type BackupConfig struct {
	BackupDir string
	Retention int
	Hour      int
	Minute    int
	OnStartup bool
}

func getBackupConfig() BackupConfig {
	dbPath := resolveDBPath()

	backupDir := os.Getenv("BACKUP_DIR")
	if backupDir == "" {
		backupDir = filepath.Join(filepath.Dir(dbPath), "backups")
	}

	retention := 7
	if val := os.Getenv("BACKUP_RETENTION"); val != "" {
		if n, err := fmt.Sscanf(val, "%d", &retention); n != 1 || err != nil {
			retention = 7
		}
	}

	hour := 23
	if val := os.Getenv("BACKUP_HOUR"); val != "" {
		if n, err := fmt.Sscanf(val, "%d", &hour); n != 1 || err != nil || hour < 0 || hour > 23 {
			hour = 23
		}
	}

	minute := 59
	if val := os.Getenv("BACKUP_MINUTE"); val != "" {
		if n, err := fmt.Sscanf(val, "%d", &minute); n != 1 || err != nil || minute < 0 || minute > 59 {
			minute = 59
		}
	}

	return BackupConfig{
		BackupDir: backupDir,
		Retention: retention,
		Hour:      hour,
		Minute:    minute,
		OnStartup: envBool("BACKUP_ON_STARTUP", false),
	}
}

func PerformBackup() (string, error) {
	config := getBackupConfig()

	if err := os.MkdirAll(config.BackupDir, 0755); err != nil {
		return "", fmt.Errorf("impossibile creare directory backup %s: %w", config.BackupDir, err)
	}

	timestamp := time.Now().Format("20060102_150405")
	backupFile := filepath.Join(config.BackupDir, fmt.Sprintf("attendance_backup_%s.db", timestamp))

	_, err := DB.Exec(fmt.Sprintf(`VACUUM INTO '%s'`, backupFile))
	if err != nil {
		return "", fmt.Errorf("errore VACUUM INTO: %w", err)
	}

	log.Printf("[BACKUP] Backup completato: %s", backupFile)

	if err := rotateBackups(config); err != nil {
		log.Printf("[BACKUP] Attenzione: errore durante la rotazione dei backup: %v", err)
	}

	return backupFile, nil
}

func rotateBackups(config BackupConfig) error {
	entries, err := os.ReadDir(config.BackupDir)
	if err != nil {
		return err
	}

	var backupFiles []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasPrefix(entry.Name(), "attendance_backup_") && strings.HasSuffix(entry.Name(), ".db") {
			backupFiles = append(backupFiles, entry.Name())
		}
	}

	sort.Strings(backupFiles)

	if len(backupFiles) > config.Retention {
		toDelete := backupFiles[:len(backupFiles)-config.Retention]
		for _, f := range toDelete {
			path := filepath.Join(config.BackupDir, f)
			if err := os.Remove(path); err != nil {
				log.Printf("[BACKUP] Errore eliminazione backup vecchio %s: %v", f, err)
			} else {
				log.Printf("[BACKUP] Eliminato backup vecchio: %s", f)
			}
		}
	}

	return nil
}

func StartBackupScheduler() {
	config := getBackupConfig()
	log.Printf("[BACKUP] Scheduler avviato - backup giornaliero alle %02d:%02d, retention: %d copie, avvio_immediato: %v, dir: %s",
		config.Hour, config.Minute, config.Retention, config.OnStartup, config.BackupDir)

	if config.OnStartup {
		if _, err := PerformBackup(); err != nil {
			log.Printf("[BACKUP] Errore durante il backup iniziale: %v", err)
		}
	}

	go func() {
		for {
			now := time.Now()
			next := time.Date(now.Year(), now.Month(), now.Day(), config.Hour, config.Minute, 0, 0, now.Location())
			if !next.After(now) {
				next = next.Add(24 * time.Hour)
			}

			waitDuration := time.Until(next)
			log.Printf("[BACKUP] Prossimo backup schedulato: %s (tra %s)", next.Format("2006-01-02 15:04"), waitDuration.Round(time.Minute))

			time.Sleep(waitDuration)

			if _, err := PerformBackup(); err != nil {
				log.Printf("[BACKUP] Errore durante il backup schedulato: %v", err)
			}
		}
	}()
}

type BackupInfo struct {
	Filename  string    `json:"filename"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
}

func GetBackupList() ([]BackupInfo, error) {
	config := getBackupConfig()

	entries, err := os.ReadDir(config.BackupDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []BackupInfo{}, nil
		}
		return nil, err
	}

	var backups []BackupInfo
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "attendance_backup_") || !strings.HasSuffix(entry.Name(), ".db") {
			continue
		}

		info, err := entry.Info()
		if err != nil {
			continue
		}

		backups = append(backups, BackupInfo{
			Filename:  entry.Name(),
			Size:      info.Size(),
			CreatedAt: info.ModTime(),
		})
	}

	sort.Slice(backups, func(i, j int) bool {
		return backups[i].CreatedAt.After(backups[j].CreatedAt)
	})

	return backups, nil
}
