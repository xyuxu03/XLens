package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func (r *Router) systemReady(c *gin.Context) bool {
	if r.svc.System == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "system service not configured"})
		return false
	}
	return true
}

func (r *Router) systemHealth(c *gin.Context) {
	if !r.systemReady(c) {
		return
	}
	health, err := r.svc.System.Health(c.Request.Context())
	response(c, health, err, http.StatusOK)
}

func (r *Router) systemVersion(c *gin.Context) {
	if !r.systemReady(c) {
		return
	}
	version, err := r.svc.System.Version(c.Request.Context())
	response(c, version, err, http.StatusOK)
}

func (r *Router) systemUpdateCheck(c *gin.Context) {
	if !r.systemReady(c) {
		return
	}
	update, err := r.svc.System.CheckUpdate(c.Request.Context())
	response(c, update, err, http.StatusOK)
}

func (r *Router) listSystemBackups(c *gin.Context) {
	if !r.systemReady(c) {
		return
	}
	backups, err := r.svc.System.ListBackups(c.Request.Context())
	response(c, gin.H{"items": backups, "total": len(backups)}, err, http.StatusOK)
}

func (r *Router) createSystemBackup(c *gin.Context) {
	if !r.systemReady(c) {
		return
	}
	backup, err := r.svc.System.CreateBackup(c.Request.Context())
	if err == nil {
		r.recordAudit(c, "system_backup_created", "system_backup", backup.Name, "")
	}
	response(c, backup, err, http.StatusCreated)
}

func (r *Router) downloadSystemBackup(c *gin.Context) {
	if !r.systemReady(c) {
		return
	}
	path, err := r.svc.System.BackupPath(c.Param("name"))
	if err != nil {
		mapError(c, err)
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.FileAttachment(path, c.Param("name"))
}

func (r *Router) deleteSystemBackup(c *gin.Context) {
	if !r.systemReady(c) {
		return
	}
	if err := r.svc.System.DeleteBackup(c.Request.Context(), c.Param("name")); err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	r.recordAudit(c, "system_backup_deleted", "system_backup", c.Param("name"), "")
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func (r *Router) restoreSystemBackup(c *gin.Context) {
	if !r.systemReady(c) {
		return
	}
	result, err := r.svc.System.StageRestore(c.Request.Context(), c.Request.Body, c.Request.ContentLength)
	if err == nil {
		r.recordAudit(c, "system_restore_staged", "system_backup", result.ID, "")
	}
	response(c, result, err, http.StatusAccepted)
}
