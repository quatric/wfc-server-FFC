package api

import (
	"net/http"
	"time"
	"wwfc/gpcm"
	"wwfc/logging"

	"github.com/logrusorgru/aurora/v3"
)

type BanRequestSpec struct {
	AuthInfo
	ProfileID    uint32 `json:"pid"`
	Days         uint64 `json:"days"`
	Hours        uint64 `json:"hours"`
	Minutes      uint64 `json:"minutes"`
	Tos          bool   `json:"tos"`
	Reason       string `json:"reason"`
	ReasonHidden string `json:"reason_hidden"`
	Moderator    string `json:"moderator"`
}

// banMinutes adds up a ban's length, at most 100 years (batch 98: longer ones overflowed and had expired at once).
func banMinutes(days, hours, minutes uint64) uint64 {
	const most = 100 * 365 * 24 * 60
	if days > most || hours > most || minutes > most {
		return most
	}
	return min(days*24*60+hours*60+minutes, most)
}

func HandleBan(w http.ResponseWriter, r *http.Request) {
	req := BanRequestSpec{}
	err := parsePost(r, w, &req, RoleModerator)
	if err != nil {
		return
	}

	if req.ProfileID == 0 {
		replyError(w, http.StatusBadRequest, APIErrorInvalidProfileID)
		return
	}

	if req.Reason == "" {
		replyError(w, http.StatusBadRequest, APIErrorInvalidReason)
		return
	}

	moderator := req.Moderator
	if moderator == "" {
		moderator = "admin"
	}

	minutes := banMinutes(uint64(req.Days), uint64(req.Hours), uint64(req.Minutes))
	if minutes == 0 {
		replyError(w, http.StatusBadRequest, APIErrorInvalidBanLength)
		return
	}

	length := time.Duration(minutes) * time.Minute

	found, err := db.BanUser(req.ProfileID, req.Tos, length, req.Reason, req.ReasonHidden, moderator)
	if err != nil {
		replyError(w, http.StatusInternalServerError, APIErrorBanFailed)
		return
	}
	if !found {
		replyError(w, http.StatusNotFound, APIErrorInvalidProfileID)
		return
	}

	replyOK(w, nil)

	gpcm.KickPlayerCustomMessage(req.ProfileID, req.Reason, gpcm.WWFCMsgProfileRestrictedCustom)

	logging.Event("profile_banned", map[string]any{
		"profile_id":     req.ProfileID,
		"tos_violation":  req.Tos,
		"length_minutes": minutes,
		"reason":         req.Reason,
		"reason_hidden":  req.ReasonHidden,
		"moderator":      moderator,
	})

	logging.Notice("API:"+moderator, "Ban:", aurora.Cyan(req.ProfileID), "TOS:", aurora.Cyan(req.Tos), "Length:", aurora.Cyan(length), "Reason:", aurora.BrightCyan(req.Reason), "Reason (Hidden):", aurora.BrightCyan(req.ReasonHidden))
}
