package api

import "net/http"

func (s *server) recoveryCodes(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if !decode(w, r, &req) {
		return
	}
	factor, err := s.store.TOTP()
	if err != nil {
		internalError(w, err)
		return
	}
	if !factor.Enabled {
		fail(w, http.StatusConflict, "enable TOTP first")
		return
	}
	if status, msg := s.checkTOTP(w, r, factor.Secret, req.Code); status != 0 {
		fail(w, status, msg)
		return
	}
	codes := make([]string, 10)
	for i := range codes {
		codes[i] = randomHex(16)
	}
	if err = s.store.ReplaceRecoveryCodes(factor.Secret, codes); err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"codes": codes})
}
