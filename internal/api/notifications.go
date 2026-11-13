package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/xyuxu/xlens/internal/notify"
	svcnotify "github.com/xyuxu/xlens/internal/service/notify"
)

func (r *Router) notifyStoreReady(c *gin.Context) bool {
	if r.svc.Notifications == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "notification store not configured"})
		return false
	}
	return true
}

func (r *Router) listNotifyEvents(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"events": svcnotify.EventCatalog(), "kinds": notify.Kinds()})
}

func (r *Router) listChannels(c *gin.Context) {
	if !r.notifyStoreReady(c) {
		return
	}
	list, err := r.svc.Notifications.List(c.Request.Context(), r.resolvePID(c))
	response(c, list, err, http.StatusOK)
}

func (r *Router) getChannel(c *gin.Context) {
	if !r.notifyStoreReady(c) {
		return
	}
	ch, err := r.svc.Notifications.Get(c.Request.Context(), c.Param("ref"))
	response(c, ch, err, http.StatusOK)
}

func (r *Router) createChannel(c *gin.Context) {
	if !r.notifyStoreReady(c) {
		return
	}
	var req svcnotify.NotificationChannelRequest
	if !bind(c, &req) {
		return
	}
	ch, err := r.svc.Notifications.Create(c.Request.Context(), req)
	response(c, ch, err, http.StatusCreated)
}

func (r *Router) updateChannel(c *gin.Context) {
	if !r.notifyStoreReady(c) {
		return
	}
	var req svcnotify.NotificationChannelRequest
	if !bind(c, &req) {
		return
	}
	ch, err := r.svc.Notifications.Update(c.Request.Context(), c.Param("ref"), req)
	response(c, ch, err, http.StatusOK)
}

func (r *Router) deleteChannel(c *gin.Context) {
	if !r.notifyStoreReady(c) {
		return
	}
	err := r.svc.Notifications.Delete(c.Request.Context(), c.Param("ref"))
	response(c, gin.H{"deleted": true}, err, http.StatusOK)
}

func (r *Router) testChannel(c *gin.Context) {
	if !r.notifyStoreReady(c) {
		return
	}
	err := r.svc.Notifications.Test(c.Request.Context(), c.Param("ref"))
	if err != nil {
		response(c, nil, err, http.StatusBadGateway)
		return
	}
	response(c, gin.H{"sent": true}, nil, http.StatusOK)
}
