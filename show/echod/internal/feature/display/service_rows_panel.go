//go:build panel && !dot

package display

import (
	"sync"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/panelservice"
)

// The General card's service rows (feature/panelservice): the app's settings, the start page again,
// and restarting the app or the tablet, each restart asking twice.

var serviceArm struct {
	sync.Mutex
	id string
	at time.Time
}

func serviceRows(now time.Time) []settingRow {
	s := panelservice.Get()
	if !s.Can(panelservice.Restart) {
		return nil // an app from before these
	}
	var rows []settingRow
	if s.Can(panelservice.Settings) {
		rows = append(rows, settingRow{id: "svc_settings", label: tr("start_page"), sub: tr("start_page_sub"),
			kind: ctlButton, button: tr("ui_open")})
	}
	if s.Can(panelservice.Reload) {
		rows = append(rows, settingRow{id: "svc_reload", label: tr("reload_start_page"), kind: ctlButton, button: tr("reload")})
	}
	rows = append(rows, restartRow("svc_restart", tr("restart_app"), now))
	if s.Can(panelservice.Reboot) {
		return append(rows, restartRow("svc_reboot", tr("restart_tablet"), now))
	}
	return append(rows, settingRow{label: tr("restart_tablet"), sub: tr("restart_tablet_needs_owner"), kind: ctlValue})
}

func restartRow(id, label string, now time.Time) settingRow {
	row := settingRow{id: id, label: label, kind: ctlDanger, button: tr("restart")}
	serviceArm.Lock()
	armed := serviceArm.id == id && now.Sub(serviceArm.at) < restartWindow
	serviceArm.Unlock()
	if armed {
		row.sub, row.button = tr("ui_tap_again_to_restart_now"), tr("ui_confirm")
	}
	return row
}

func serviceTap(id string) {
	s := panelservice.Get()
	switch id {
	case "svc_settings":
		s.Do(panelservice.Settings)
	case "svc_reload":
		s.Do(panelservice.Reload)
	case "svc_restart", "svc_reboot":
		serviceArm.Lock()
		armed := serviceArm.id == id && time.Since(serviceArm.at) < restartWindow
		serviceArm.id, serviceArm.at = id, time.Now()
		if armed {
			serviceArm.id = ""
		}
		serviceArm.Unlock()
		switch {
		case armed && id == "svc_restart":
			s.Do(panelservice.Restart)
		case armed:
			s.Do(panelservice.Reboot)
		}
	}
}
