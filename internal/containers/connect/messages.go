package connect

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"

	"github.com/DevWolk/garminctl/internal/containers/apps"
	"github.com/DevWolk/garminctl/internal/ship/deviceinfo"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// DeviceMessage is one item Garmin Connect wants delivered to the watch.
type DeviceMessage struct {
	MessageID         int64  `json:"messageId"`
	MessageType       string `json:"messageType"`
	MessageStatus     string `json:"messageStatus"`
	DeviceID          int64  `json:"deviceId"`
	DeviceName        string `json:"deviceName"`
	DeviceXMLDataType string `json:"deviceXmlDataType"`
	MetaData          struct {
		FileType    string `json:"fileType"`
		MessageURL  string `json:"messageUrl"`
		Absolute    bool   `json:"absolute"`
		MessageName string `json:"messageName"`
		AppDetails  any    `json:"appDetails"`
	} `json:"metaData"`
}

// MessagesAction lists what Connect has queued for the watch.
type MessagesAction struct{ cloudFor CloudFor }

// Run delivers nothing.
func (a MessagesAction) Run(ctx context.Context, sess *watchsession.Session) ([]DeviceMessage, error) {
	return queuedMessages(ctx, a.cloudFor(sess))
}

func queuedMessages(ctx context.Context, c *Cloud) ([]DeviceMessage, error) {
	id, err := c.deviceID(ctx)
	if err != nil {
		return nil, err
	}

	var r struct {
		Messages []DeviceMessage `json:"messages"`
	}
	if err := c.gc.GetJSON(ctx, fmt.Sprintf("/device-service/devicemessage/messages?device_id=%d", id), &r); err != nil {
		return nil, err
	}

	return r.Messages, nil
}

// PullTask delivers what Connect has queued to the watch.
type PullTask struct{}

// Run downloads every queued message, writes it where the watch expects it and
// tells Connect it was received. A message
// another pull of this process is delivering or has written is skipped; one it
// wrote without telling Connect is acknowledged and reported with the earlier
// write.
func (t PullTask) Run(ctx context.Context, c *Cloud) ([]PulledFile, error) {
	pass, err := t.pass(ctx, c, func(DeviceMessage) bool { return true })

	return pass.files, err
}

// Queued fetches what Connect queued for the watch under one message
// type. Connect queues the file a moment after the request that caused it,
// so this tries a few times. It stops waiting when another pull of this
// process is already delivering such a message and reports that instead:
// that pull cannot write before the caller releases the watch. What was
// pulled before an error is returned with it.
func (t PullTask) Queued(ctx context.Context, c *Cloud, messageType string) (pulled []PulledFile, delivering bool, err error) {
	for range 4 {
		pass, err := t.pass(ctx, c, func(m DeviceMessage) bool { return m.MessageType == messageType })
		pulled = append(pulled, pass.files...)

		if err != nil {
			return pulled, false, err
		}

		if pass.settled || pass.delivering {
			return pulled, pass.delivering, nil
		}

		if err := sleepCtx(ctx, pullRetryDelay); err != nil {
			return pulled, false, err
		}
	}

	return pulled, false, nil
}

// pullPass is what one pass over Connect's queue did.
type pullPass struct {
	files []PulledFile
	// settled: the pass delivered a message itself or reported a failure. A
	// pass that only acknowledged an earlier write leaves it unset, because
	// the file a caller waits for may still follow.
	settled bool
	// delivering: another pull of this process holds a matching message.
	delivering bool
}

func (PullTask) pass(ctx context.Context, c *Cloud, match func(DeviceMessage) bool) (pullPass, error) {
	var pass pullPass

	msgs, err := queuedMessages(ctx, c)
	if err != nil {
		return pass, err
	}

	dx, err := c.deviceXML(ctx)
	if err != nil {
		return pass, err
	}

	for _, m := range msgs {
		if m.MessageStatus != "new" && m.MessageStatus != "" {
			continue
		}

		if !match(m) {
			continue
		}

		if err := c.ended(ctx); err != nil {
			return pass, err
		}

		pullClaimed(ctx, c, dx, m, &pass)
	}

	return pass, c.invalidateApps(ctx)
}

// pullClaimed handles one matching message according to its claim.
func pullClaimed(ctx context.Context, c *Cloud, dx *deviceinfo.DeviceXML, m DeviceMessage, pass *pullPass) {
	state, written := c.claims.claim(m.MessageID)

	switch state {
	case claimSkip:
	case claimBusy:
		pass.delivering = true
	case claimAck:
		err := acknowledge(ctx, c, m.MessageID)
		c.claims.finish(written, err == nil)

		if err != nil {
			written.Error = "written earlier, but Connect was not told: " + err.Error()
			pass.settled = true
		}

		pass.files = append(pass.files, written)
	case claimDeliver:
		pf := pullMessage(ctx, c, dx, m)
		c.claims.finish(pf, pf.Path != "" && pf.Error == "")

		pass.files = append(pass.files, pf)
		pass.settled = true
	}
}

// pullMessage downloads one queued message, writes it and acknowledges it.
func pullMessage(ctx context.Context, c *Cloud, dx *deviceinfo.DeviceXML, m DeviceMessage) PulledFile {
	pf := PulledFile{MessageID: m.MessageID, Type: m.MessageType, Name: m.MetaData.MessageName}

	data, err := c.gc.Download(ctx, m.MetaData.MessageURL)
	if err != nil {
		pf.Error = err.Error()
		return pf
	}

	if isCheckBack(data) {
		pf.Skipped = "a TrueUp check_back file for aligning several devices; not written"
		if err := acknowledge(ctx, c, m.MessageID); err != nil {
			pf.Error = "not written, and Connect was not told: " + err.Error()
		}

		return pf
	}

	target := targetFor(dx, m)
	if target == "" {
		pf.Error = fmt.Sprintf("no place on the watch for %s files (%s); left in Connect's queue", m.MetaData.FileType, m.DeviceXMLDataType)
		return pf
	}

	if err := deliver(ctx, c, target, data); err != nil {
		pf.Error = err.Error()
		return pf
	}

	pf.Path, pf.Bytes = target, len(data)
	if err := acknowledge(ctx, c, m.MessageID); err != nil {
		pf.Error = "written, but Connect was not told: " + err.Error()
	}

	return pf
}

// deliver writes a pulled file where the watch expects it; app binaries go
// through the (possibly hidden) app folder.
func deliver(ctx context.Context, c *Cloud, target string, data []byte) error {
	_, err := c.withWatch(ctx, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		if strings.HasPrefix(target, apps.AppFolder+"/") {
			return apps.WriteAppFile(ctx, sess, path.Base(target), data)
		}

		if err := sess.EnsureDir(ctx, path.Dir(target)); err != nil {
			return nil, err
		}

		return nil, sess.WriteFile(ctx, target, data)
	})

	return err
}

func acknowledge(ctx context.Context, c *Cloud, id int64) error {
	p := fmt.Sprintf("/device-service/devicemessage/message/%d?status=received", id)
	err := c.gc.SendJSON(ctx, http.MethodPut, p, nil, nil)

	if he, ok := errors.AsType[*gc.HTTPError](err); ok && (he.Status == http.StatusMethodNotAllowed || he.Status == http.StatusNotFound) {
		err = c.gc.SendJSON(ctx, http.MethodPost, p, nil, nil)
	}

	return err
}

func randomName(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)

	return strings.ToUpper(hex.EncodeToString(b))
}

// targetFor picks the watch path for a message from the device XML.
func targetFor(dx *deviceinfo.DeviceXML, m DeviceMessage) string {
	ft := strings.ToUpper(m.MetaData.FileType)
	if ft == "BRAIN" || ft == "PRG" {
		return apps.AppFolder + "/" + randomName(4) + ".PRG"
	}

	if ft == "FIT" {
		return watchsession.PathNewFiles + "/" + watchsession.NewFileID() + ".FIT"
	}

	for _, dt := range dx.DataTypes {
		if !strings.EqualFold(dt.Name, m.DeviceXMLDataType) {
			continue
		}

		for _, f := range dt.Files {
			if f.Direction == "InputToUnit" || f.Direction == "InputOutput" {
				ext := strings.TrimPrefix(f.Extension, ".")
				return strings.TrimRight(f.Path, "/") + "/" + randomName(4) + "." + ext
			}
		}
	}

	return ""
}
