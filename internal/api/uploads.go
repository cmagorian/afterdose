package api

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"afterdose/internal/model"
	"afterdose/internal/source"
	"afterdose/internal/store"
	"afterdose/internal/wall"
)

// maxUpload caps an uploaded export. A year of CareLink CSV is a few megabytes.
const maxUpload = 20 << 20

// upload stores a file the patient exported from a source by hand. The rows in
// it replace what was stored for the days it covers.
func (a *app) upload(r *http.Request, user model.User) (model.PatientSummary, error) {
	id, err := a.access(r, user, "upload")
	if err != nil {
		return model.PatientSummary{}, err
	}
	src, err := a.source(r)
	if err != nil {
		return model.PatientSummary{}, err
	}
	batch, err := a.parseUpload(r, src, id)
	if err != nil {
		return model.PatientSummary{}, err
	}
	if len(batch.Glucose)+len(batch.Doses) == 0 {
		return model.PatientSummary{}, fmt.Errorf("%w: the file has no readings or doses", errBadRequest)
	}
	if err := a.saveUpload(id, src, batch, time.Now()); err != nil {
		return model.PatientSummary{}, err
	}
	return a.Store.Summary(id)
}

// parseUpload reads the request body as one of src's files.
func (a *app) parseUpload(r *http.Request, src source.Source, patientID uint) (model.Batch, error) {
	uploader, err := uploaderOf(src)
	if err != nil {
		return model.Batch{}, err
	}
	body, err := readUpload(r)
	if err != nil {
		return model.Batch{}, err
	}

	// One file is read at a time, so uploads together cannot use up the memory.

	a.reading.Lock()
	defer a.reading.Unlock()
	batch, err := uploader.Upload(body, model.Owner{PatientID: patientID, Source: src.Name()})
	if err == nil {
		err = batch.Check(wall.Of(time.Now()))
	}
	if err != nil {
		return model.Batch{}, fmt.Errorf("%w: %v", errBadRequest, err)
	}
	return batch, nil
}

// uploaderOf returns src as an Uploader, or a bad request when it takes no files.
func uploaderOf(src source.Source) (source.Uploader, error) {
	uploader, ok := src.(source.Uploader)
	if !ok {
		return nil, fmt.Errorf("%w: %s takes no uploads", errBadRequest, src.Label())
	}
	return uploader, nil
}

// saveUpload stores an uploaded batch and updates the patient's link. The
// patient agreed to the upload at consentAt.
func (a *app) saveUpload(patientID uint, src source.Source, batch model.Batch, consentAt time.Time) error {
	defer a.Syncer.Lock(patientID, src.Name())()
	link, err := a.Store.Link(patientID, src.Name())
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	link.PatientID, link.Source, link.Error = patientID, src.Name(), ""
	link.Status = link.Status.AfterUpload()
	link.ConsentAt = model.Later(link.ConsentAt, consentAt)
	link.LastSyncAt = time.Now()
	link.DataThrough = model.Later(link.DataThrough, batch.Latest())
	return a.Store.SaveBatch(&link, batch)
}

// readUpload reads the request body, refusing one larger than maxUpload.
func readUpload(r *http.Request) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxUpload+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxUpload {
		return nil, fmt.Errorf("%w: the file is larger than %d MB", errBadRequest, maxUpload>>20)
	}
	return body, nil
}
