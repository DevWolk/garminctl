package connect

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/DevWolk/garminctl/internal/containers/apps"
	"github.com/DevWolk/garminctl/internal/ship/device"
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
func (a MessagesAction) Run(ctx context.Context) ([]DeviceMessage, error) {
	cloud := a.cloudFor(0)

	unitID, err := cloud.unitID(ctx)
	if err != nil {
		return nil, err
	}

	return queuedMessages(ctx, cloud, unitID)
}

func queuedMessages(ctx context.Context, c *Cloud, unitID uint64) ([]DeviceMessage, error) {
	var r struct {
		Messages []DeviceMessage `json:"messages"`
	}
	if err := c.gc.GetJSON(ctx, fmt.Sprintf("/device-service/devicemessage/messages?device_id=%d", unitID), &r); err != nil {
		return nil, err
	}

	return r.Messages, nil
}

// PullTask delivers what Connect has queued to the watch. A message that this process
// has written is skipped; one it wrote without telling Connect is acknowledged and
// reported with the earlier write.
type PullTask struct{}

// Run downloads every queued message, writes it where the watch expects it and tells
// Connect it was received; progress gets a line for each one. It takes a turn for each
// message, so a delivery that comes meanwhile waits for one file, not for all of them.
func (PullTask) Run(ctx context.Context, c *Cloud, progress Progress) ([]PulledFile, error) {
	unitID, err := c.unitID(ctx)
	if err != nil {
		return nil, err
	}

	messages, err := waiting(ctx, c, unitID, func(DeviceMessage) bool { return true })
	if err != nil {
		return nil, err
	}

	var pulled []PulledFile

	for _, m := range messages {
		files, err := pullInTurn(ctx, c, m)
		if err != nil {
			return pulled, err
		}

		for _, file := range files {
			progress(file.line())
		}

		pulled = append(pulled, files...)
	}

	return pulled, c.ended(ctx)
}

// Deliver has Connect queue a file for the watch with request and brings it there, with
// what is queued under the same message type already. Connect queues the file a moment
// later, so this looks for it a few times and takes the first one that is new for the
// file of the request; the others are marked as Waited. Its turn lasts from before
// request to the end, so no other pull takes the file. queued tells that request
// succeeded: what has not come by then is left to the next sync. What was pulled before
// an error is returned with it.
func (PullTask) Deliver(ctx context.Context, c *Cloud, messageType string, request func() error) (pulled []PulledFile, queued bool, err error) {
	end, err := c.turn(ctx)
	if err != nil {
		return nil, false, err
	}
	defer end()

	unitID, err := c.unitID(ctx)
	if err != nil {
		return nil, false, err
	}

	// Connect may do what request asks although it cannot list its queue now. What it
	// lists first after that may have waited, too, so that does not end the search.
	d := &delivery{cloud: c, unitID: unitID, messageType: messageType, seen: map[int64]bool{}}
	earlier, err := d.look(ctx)
	known := err == nil

	if err := request(); err != nil {
		return nil, false, err
	}

	err = d.take(ctx, earlier)
	if known {
		d.markWaited()
	}

	if err == nil {
		err = d.search(ctx, known)
	}

	return d.pulled, true, err
}

// delivery brings the files that Connect queues under one message type to the watch.
type delivery struct {
	cloud       *Cloud
	unitID      uint64
	messageType string
	seen        map[int64]bool // the messages that were listed
	pulled      []PulledFile
}

// search looks for the file of the request. known tells that the queue was listed before
// the request, so the next message is the one.
func (d *delivery) search(ctx context.Context, known bool) error {
	listed := false // since the request

	for try := 1; ; try++ {
		came, missed := d.look(ctx)
		if len(came) > 0 {
			d.markWaited()
		}

		if err := d.take(ctx, came); err != nil || known && len(came) > 0 {
			return err
		}

		if missed == nil {
			known, listed = true, true
		}

		if try == deliveryTries {
			if listed {
				return nil
			}

			return missed
		}

		if sleepCtx(ctx, deliveryDelay) != nil {
			return d.cloud.ended(ctx)
		}
	}
}

// look lists the messages that are new since the last look. Connect has a few seconds to
// answer, because every other pull waits for its turn meanwhile.
func (d *delivery) look(ctx context.Context) ([]DeviceMessage, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, lookLimit, errors.New("reading the queue took too long"))
	defer cancel()

	messages, err := waiting(ctx, d.cloud, d.unitID, func(m DeviceMessage) bool {
		return m.MessageType == d.messageType && !d.seen[m.MessageID]
	})
	for _, m := range messages {
		d.seen[m.MessageID] = true
	}

	return messages, err
}

func (d *delivery) take(ctx context.Context, messages []DeviceMessage) error {
	files, err := pullAll(ctx, d.cloud, messages)
	d.pulled = append(d.pulled, files...)

	return err
}

// markWaited marks the files pulled so far as older than the one that was asked for.
func (d *delivery) markWaited() {
	for i := range d.pulled {
		d.pulled[i].Waited = true
	}
}

// waiting lists the messages that Connect has for the watch device and keep takes.
func waiting(ctx context.Context, c *Cloud, unitID uint64, keep func(DeviceMessage) bool) ([]DeviceMessage, error) {
	messages, err := queuedMessages(ctx, c, unitID)
	if err != nil {
		return nil, cmp.Or(c.ended(ctx), err)
	}

	return slices.DeleteFunc(messages, func(m DeviceMessage) bool {
		return m.MessageStatus != "new" && m.MessageStatus != "" || !keep(m)
	}), nil
}

func pullInTurn(ctx context.Context, c *Cloud, m DeviceMessage) ([]PulledFile, error) {
	end, err := c.turn(ctx)
	if err != nil {
		return nil, err
	}
	defer end()

	return pull(ctx, c, m), nil
}

// pullAll pulls one message after another until the watch is gone.
func pullAll(ctx context.Context, c *Cloud, messages []DeviceMessage) ([]PulledFile, error) {
	var pulled []PulledFile

	for _, m := range messages {
		if err := c.ended(ctx); err != nil {
			return pulled, err
		}

		pulled = append(pulled, pull(ctx, c, m)...)
	}

	return pulled, c.ended(ctx)
}

// pull delivers one message. Of one that was written before, it only tells Connect,
// and does nothing when Connect knows.
func pull(ctx context.Context, c *Cloud, m DeviceMessage) []PulledFile {
	earlier, written := c.deliveries.written[m.MessageID]
	if !written {
		file := pullMessage(ctx, c, m)
		c.deliveries.remember(file, file.Error == "")

		return []PulledFile{file}
	}

	if earlier.acked {
		return nil
	}

	err := acknowledge(ctx, c, m.MessageID)
	c.deliveries.remember(earlier.file, err == nil)

	if err != nil {
		earlier.file.Error = "written earlier, but Connect was not told: " + err.Error()
	}

	return []PulledFile{earlier.file}
}

// pullMessage downloads one queued message, writes it and acknowledges it.
func pullMessage(ctx context.Context, c *Cloud, m DeviceMessage) PulledFile {
	pulled := PulledFile{MessageID: m.MessageID, Type: m.MessageType, Name: m.MetaData.MessageName}

	data, err := c.gc.Download(ctx, m.MetaData.MessageURL)
	if err != nil {
		pulled.Error = err.Error()
		return pulled
	}

	if isCheckBack(data) {
		pulled.Skipped = "a TrueUp check_back file for aligning several devices; not written"
		if err := acknowledge(ctx, c, m.MessageID); err != nil {
			pulled.Error = "not written, and Connect was not told: " + err.Error()
		}

		return pulled
	}

	dx, err := c.deviceXML(ctx)
	if err != nil {
		pulled.Error = err.Error()
		return pulled
	}

	target := targetFor(dx, m)
	if target == "" {
		pulled.Error = fmt.Sprintf("no place on the watch for %s files (%s); left in Connect's queue", m.MetaData.FileType, m.DeviceXMLDataType)
		return pulled
	}

	if err := deliver(ctx, c, target, data); err != nil {
		pulled.Error = err.Error()
		return pulled
	}

	pulled.Path, pulled.Bytes = target, len(data)
	if err := acknowledge(ctx, c, m.MessageID); err != nil {
		pulled.Error = "written, but Connect was not told: " + err.Error()
	}

	return pulled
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

// acknowledge tells Connect that a message is done with. It goes on for a moment after
// the caller has left or the watch is gone: the next process would write a message again
// that Connect was not told about.
func acknowledge(ctx context.Context, c *Cloud, id int64) error {
	ctx, cancel := device.Lingering(ctx)
	defer cancel()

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
