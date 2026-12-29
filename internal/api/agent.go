package api

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"afterdose/internal/model"
	"afterdose/internal/store"
)

// maxNotes is how many notes one request can carry. CareLink holds about a day of them.
const maxNotes = 500

// createAgentKey makes the key the agent on a patient's computer sends files
// with. Only the patient can make one, because it stands for their consent.
func (a *app) createAgentKey(r *http.Request, user model.User) (model.NewAgentKey, error) {
	id, err := a.ownAccess(r, user, "create agent key")
	if err != nil {
		return model.NewAgentKey{}, err
	}
	src, err := a.source(r)
	if err != nil {
		return model.NewAgentKey{}, err
	}
	uploader, err := uploaderOf(src)
	if err != nil {
		return model.NewAgentKey{}, err
	}
	if !uploader.Files().Agent {
		return model.NewAgentKey{}, fmt.Errorf("%w: %s takes files by hand only", errBadRequest, src.Label())
	}
	token, err := randomToken()
	if err != nil {
		return model.NewAgentKey{}, err
	}
	key := model.AgentKey{PatientID: id, Source: src.Name(), KeyHash: hashToken(token)}
	if err := a.Store.SaveAgentKey(&key); err != nil {
		return model.NewAgentKey{}, err
	}
	return model.NewAgentKey{Key: token, AgentKey: key}, nil
}

func (a *app) deleteAgentKey(r *http.Request, user model.User) (noContent, error) {
	id, err := a.access(r, user, "revoke agent key")
	if err != nil {
		return noContent{}, err
	}
	src, err := a.source(r)
	if err != nil {
		return noContent{}, err
	}
	return noContent{}, a.Store.DeleteAgentKey(id, src.Name())
}

// agentUpload stores one file from a patient's agent. The key decides the
// patient and the source, and the answer carries no data. The file replaces
// everything stored in the requested span, so a dose deleted at the source goes too.
func (a *app) agentUpload(r *http.Request) (noContent, error) {
	key, err := a.agentAccess(r, "agent upload")
	if err != nil {
		return noContent{}, err
	}
	src, ok := a.Sources[key.Source]
	if !ok {
		return noContent{}, fmt.Errorf("%w: unknown source", store.ErrNotFound)
	}
	span, err := a.span(r)
	if err != nil {
		return noContent{}, err
	}
	batch, err := a.parseUpload(r, src, key.PatientID)
	if err != nil {
		return noContent{}, err
	}
	if err := a.saveUpload(key.PatientID, src, batch.Over(span), key.CreatedAt); err != nil {
		return noContent{}, err
	}
	return noContent{}, a.Store.TouchAgentKey(key, time.Now())
}

// agentNotes stores the notes a patient typed on recent doses.
func (a *app) agentNotes(r *http.Request) (noContent, error) {
	key, err := a.agentAccess(r, "agent notes")
	if err != nil {
		return noContent{}, err
	}
	notes, err := decode[[]model.DoseNote](r)
	if err != nil {
		return noContent{}, err
	}
	if len(notes) > maxNotes {
		return noContent{}, fmt.Errorf("%w: send %d notes or fewer at a time", errBadRequest, maxNotes)
	}
	for i := range notes {
		notes[i].Owner = model.Owner{PatientID: key.PatientID, Source: key.Source}
	}
	return noContent{}, a.Store.SaveNotes(notes)
}

// agentAccess returns the request's agent key and records the access.
func (a *app) agentAccess(r *http.Request, action string) (model.AgentKey, error) {
	key, err := a.agentKey(r)
	if err != nil {
		return key, err
	}
	return key, a.Store.Audit(model.Audit{UserID: key.PatientID, PatientID: key.PatientID, Action: action})
}

// agentKey returns the agent key behind the request's bearer token.
func (a *app) agentKey(r *http.Request) (model.AgentKey, error) {
	hash, err := bearerHash(r)
	if err != nil {
		return model.AgentKey{}, err
	}
	key, err := a.Store.AgentKey(hash)
	if errors.Is(err, store.ErrNotFound) {
		return key, fmt.Errorf("%w: agent key revoked or unknown", errUnauthorized)
	}
	return key, err
}
