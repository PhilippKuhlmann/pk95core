package fileserver

import (
	"cmp"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// shares are the folders Windows connects as network drives: who may use them, the recycle bin, the earlier
// versions (snapshots) and a soft quota that only warns.
type shares struct {
	page
	Editing   string    `live:"editing,locked"` // "" = closed, "new" for a new one, else editingShare
	Name      string    `live:"name,locked"`    // of the share in the form
	Form      shareForm `live:"form"`
	Original  []grant   `live:"originalPermissions,locked"` // to see whether the rights changed
	Fixed     []right   `live:"fixed,locked"`               // rights nobody can change
	Estimate  int64     `live:"estimate,locked"`            // what the snapshots are going to take, 0 = unknown
	CanAdopt  bool      `live:"offerAdopt,locked"`          // the folder is there from a deleted share
	Snapshots string    `live:"snapshotsFor,locked"`        // name of the share whose snapshots are open
	Deleting  string    `live:"deleting,locked"`            // name of the share in question
	WithData  bool      `live:"deleteData"`
	Confirm   string    `live:"deleteConfirm"`

	items          []share
	groups         []ui.Option
	groupHint      string
	versions       snapshots
	versionsFailed *modules.Failure
	adRuns         bool
}

const (
	newShare     = "new"
	editingShare = "edit" // a share can be called "new"
)

type shareForm struct {
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Enabled     bool         `json:"enabled"`
	Hide        bool         `json:"abe"` // what one may not read
	Permissions []right      `json:"permissions"`
	Propagate   bool         `json:"propagate"`
	Recycle     recycleForm  `json:"recycle"`
	Snapshots   snapshotForm `json:"snapshots"`
	Quota       quotaForm    `json:"soft_quota"`
}

type recycleForm struct {
	Enabled bool        `json:"enabled"`
	Days    modules.Num `json:"keep_days"`
	MaxMB   modules.Num `json:"max_file_mb"`
	Exclude string      `json:"exclude"`
}

type snapshotForm struct {
	Enabled  bool     `json:"enabled"`
	Times    string   `json:"times"`
	Weekdays []string `json:"weekdays"`
	Keep     keep     `json:"keep"`
}

type keep struct {
	Recent modules.Num `json:"recent"`
	Daily  modules.Num `json:"daily"`
	Weekly modules.Num `json:"weekly"`
}

type quotaForm struct {
	SizeGB string      `json:"size_gb"`
	Warn   modules.Num `json:"warn_percent"`
	Lock   bool        `json:"lock_when_exceeded"`
}

// right is what a group may do with a share.
type right struct {
	SID        string `json:"sid"`
	Access     string `json:"access"`
	Name       string `json:"name"`
	Unresolved bool   `json:"unresolved"` // the group is gone
}

// grant is a right as it goes to the app.
type grant struct {
	SID    string `json:"sid"`
	Access string `json:"access"`
}

// share is one of /api/shares.
type share struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Enabled     bool    `json:"enabled"`
	Hidden      bool    `json:"hidden"`
	UNC         string  `json:"unc"`
	Status      string  `json:"status"`
	Permissions []right `json:"permissions"`
	Fixed       []right `json:"fixed_permissions"`
	Hide        bool    `json:"abe"`
	Recycle     struct {
		Enabled bool        `json:"enabled"`
		Days    modules.Num `json:"keep_days"`
		MaxMB   modules.Num `json:"max_file_mb"`
		Exclude []string    `json:"exclude"`
	} `json:"recycle"`
	Snapshots struct {
		Enabled  bool `json:"enabled"`
		Schedule struct {
			Times    []string `json:"times"`
			Weekdays []int    `json:"weekdays"`
		} `json:"schedule"`
		Keep     keep  `json:"keep"`
		Estimate int64 `json:"estimate_bytes"`
	} `json:"snapshots"`
	Quota struct {
		Bytes int64       `json:"size_bytes"`
		Warn  modules.Num `json:"warn_percent"`
		Lock  bool        `json:"lock_when_exceeded"`
	} `json:"soft_quota"`
	Usage struct {
		Bytes int64 `json:"bytes"`
	} `json:"usage"`
}

type snapshots struct {
	Backend string `json:"backend"`
	Items   []struct {
		ID      string   `json:"id"`
		Created int64    `json:"created_at"`
		Manual  bool     `json:"manual"`
		Files   int64    `json:"files"`
		Bytes   int64    `json:"unique_bytes"`
		KeptBy  []string `json:"kept_by"`
	} `json:"items"`
}

// byHost says that the Proxmox host makes the snapshots.
func (s *snapshots) byHost() bool { return s.Backend == "zfs-host" }

var (
	shareStates = modules.States{"ok": {"In Ordnung", "green"}, "soft_quota_warning": {"Kontingent fast voll", "amber"}, "soft_quota_exceeded": {"Kontingent überschritten", "rose"},
		"locked": {"Schreibgeschützt", "rose"}, "disabled": {"Deaktiviert", "gray"}}
	keptBy   = []ui.Option{{Value: "recent", Label: "letzte"}, {Value: "daily", Label: "täglich"}, {Value: "weekly", Label: "wöchentlich"}}
	weekdays = []ui.Option{{Value: "1", Label: "Mo"}, {Value: "2", Label: "Di"}, {Value: "3", Label: "Mi"}, {Value: "4", Label: "Do"}, {Value: "5", Label: "Fr"}, {Value: "6", Label: "Sa"}, {Value: "7", Label: "So"}}
)

func (s *share) state() modules.State { return shareStates.Of(cmp.Or(s.Status, "ok")) }

// used is how full the quota is, in percent; -1 without one.
func (s *share) used() int {
	if s.Quota.Bytes <= 0 {
		return -1
	}
	return min(100, int(math.Round(float64(s.Usage.Bytes)/float64(s.Quota.Bytes)*100)))
}

// orphans says how many rights belong to groups that are gone, "" = none.
func (s *share) orphans() string {
	n := 0
	for _, r := range s.Permissions {
		if r.Unresolved {
			n++
		}
	}
	switch n {
	case 0:
		return ""
	case 1:
		return "Ein Recht gehört zu einer gelöschten Gruppe."
	}
	return fmt.Sprint(n, " Rechte gehören zu gelöschten Gruppen.")
}

// rights in one line: "Buchhaltung: Ändern, Vertrieb: Lesen".
func (s *share) rights() string {
	if len(s.Permissions) == 0 {
		return "Nur Administratoren"
	}
	parts := make([]string, len(s.Permissions))
	for i, r := range s.Permissions {
		name := cmp.Or(r.Name, r.SID)
		parts[i] = name[strings.LastIndex(name, `\`)+1:] + ": " + ui.LabelOf(access, r.Access)
	}
	return strings.Join(parts, ", ")
}

// driveLink leads to the group policies of PK95 AD, with a network drive for this share.
func (s *share) driveLink() string {
	return modules.Link("ad", "gpo") + "?laufwerk=" + strings.ReplaceAll(url.QueryEscape(s.UNC), "+", "%20")
}

func sharePath(name string) string { return modules.Path("/api/shares/%s", name) }

func (p *shares) Render(c *live.Ctx) (templ.Component, error) {
	var list struct {
		Items []share `json:"items"`
	}
	p.read(c, "/api/shares", nil, &list)
	p.items = list.Items
	p.adRuns = p.Running(c, "ad") != nil
	if p.Editing != "" {
		p.readGroups(c)
	}
	if p.Snapshots != "" && !p.notReady {
		p.versionsFailed = p.Load(c, sharePath(p.Snapshots)+"/snapshots", nil, &p.versions)
	}
	return sharesView(p), nil
}

// readGroups offers the security groups of PK95 AD. Groups of the share that are not among them stay, with
// the name the app remembers.
func (p *shares) readGroups(c *live.Ctx) {
	known := map[string]bool{}
	if ad := p.Running(c, "ad"); ad == nil {
		p.groupHint = "PK95 AD läuft nicht: Gruppen lassen sich gerade nicht auswählen."
	} else {
		var list struct {
			Items []struct {
				SID  string `json:"sid"`
				Name string `json:"name"`
				OU   string `json:"ou_path"`
			} `json:"items"`
		}
		client, err := p.Apps.Client(ad)
		if err == nil {
			res, problem := client.Get(c, "/api/groups", url.Values{"type": {"security"}})
			switch err = problem; {
			case err != nil:
			case res.OK():
				err = res.JSON(&list)
			default:
				p.groupHint = "PK95 AD liefert die Gruppen nicht: " + said(res)
			}
		}
		if err != nil {
			p.groupHint = err.Error()
		}
		for _, g := range list.Items {
			if g.SID != "" && !known[g.SID] {
				known[g.SID] = true
				p.groups = append(p.groups, ui.Option{Value: g.SID, Label: cmp.Or(g.Name, g.SID), Hint: g.OU})
			}
		}
		if len(list.Items) > 0 && len(p.groups) == 0 {
			p.groupHint = "Die Gruppenauswahl braucht PK95 AD 1.5.0 oder neuer."
		}
	}
	for _, r := range p.Form.Permissions {
		if r.SID != "" && !known[r.SID] {
			known[r.SID] = true
			p.groups = append(p.groups, ui.Option{Value: r.SID, Label: cmp.Or(r.Name, "Unbekannt ("+r.SID+")"), Hint: ui.When(r.Unresolved, "gelöscht", "")})
		}
	}
}

// ---- form --------------------------------------------------------------------------------------

func (p *shares) create(c *live.Ctx, _ live.Args) error {
	p.close(c)
	// the defaults the app documents
	p.Form = shareForm{Enabled: true, Hide: true, Permissions: []right{},
		Recycle:   recycleForm{Enabled: true, Days: "30", MaxMB: "0", Exclude: "*.tmp, ~$*, *.~*"},
		Snapshots: snapshotForm{Enabled: true, Times: "07:00, 12:00, 17:00", Weekdays: []string{"1", "2", "3", "4", "5"}, Keep: keep{"12", "14", "8"}},
		Quota:     quotaForm{Warn: "90"}}
	p.Name, p.Original, p.Fixed, p.Estimate, p.Editing = "", nil, nil, 0, newShare
	return nil
}

func (p *shares) edit(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	name := args.String(0)
	res, err := p.Send(c, modules.Request{Method: http.MethodGet, Path: sharePath(name)})
	if res == nil {
		return err
	}
	var s share
	if err := res.JSON(&s); err != nil {
		return err
	}
	p.close(c)
	p.Form = s.form()
	p.Name, p.Original, p.Fixed, p.Estimate, p.Editing = cmp.Or(s.Name, name), p.Form.grants(), s.Fixed, s.Snapshots.Estimate, editingShare
	return nil
}

func (s *share) form() shareForm {
	f := shareForm{Name: s.Name, Description: s.Description, Enabled: s.Enabled, Hide: s.Hide, Permissions: s.Permissions,
		Recycle:   recycleForm{s.Recycle.Enabled, s.Recycle.Days, s.Recycle.MaxMB, strings.Join(s.Recycle.Exclude, ", ")},
		Snapshots: snapshotForm{Enabled: s.Snapshots.Enabled, Times: strings.Join(s.Snapshots.Schedule.Times, ", "), Weekdays: []string{}, Keep: s.Snapshots.Keep},
		Quota:     quotaForm{gigabytes(s.Quota.Bytes), s.Quota.Warn, s.Quota.Lock}}
	if f.Permissions == nil {
		f.Permissions = []right{}
	}
	for _, d := range s.Snapshots.Schedule.Weekdays {
		f.Snapshots.Weekdays = append(f.Snapshots.Weekdays, strconv.Itoa(d))
	}
	return f
}

// body is the form for the app, without the name and the rights.
func (f *shareForm) body() map[string]any {
	days := []int{}
	for _, d := range f.Snapshots.Weekdays {
		if n, err := strconv.Atoi(d); err == nil {
			days = append(days, n)
		}
	}
	slices.Sort(days)
	return map[string]any{
		"description": strings.TrimSpace(f.Description), "enabled": f.Enabled, "abe": f.Hide,
		"recycle": map[string]any{"enabled": f.Recycle.Enabled, "keep_days": f.Recycle.Days.Typed(), "max_file_mb": f.Recycle.MaxMB.Typed(), "exclude": split(f.Recycle.Exclude)},
		"snapshots": map[string]any{"enabled": f.Snapshots.Enabled,
			"schedule": map[string]any{"times": split(f.Snapshots.Times), "weekdays": slices.Compact(days)},
			"keep":     map[string]any{"recent": f.Snapshots.Keep.Recent.Typed(), "daily": f.Snapshots.Keep.Daily.Typed(), "weekly": f.Snapshots.Keep.Weekly.Typed()}},
		"soft_quota": map[string]any{"size_bytes": bytesOf(f.Quota.SizeGB), "warn_percent": f.Quota.Warn.Typed(), "lock_when_exceeded": f.Quota.Lock},
	}
}

func (f *shareForm) grants() []grant {
	out := make([]grant, len(f.Permissions))
	for i, r := range f.Permissions {
		out[i] = grant{strings.TrimSpace(r.SID), r.Access}
	}
	return out
}

// split takes a list that is written as one text, with commas or lines.
func split(text string) []string {
	out := []string{}
	for _, v := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == '\n' }) {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

const gib = 1 << 30

// bytesOf reads "100" or "1,5" GB, "" is 0 = no quota. What is no size stays as typed, for the app to refuse.
func bytesOf(gb string) any {
	gb = strings.ReplaceAll(strings.TrimSpace(gb), ",", ".")
	if gb == "" {
		return 0
	}
	v, err := strconv.ParseFloat(gb, 64)
	if err != nil || !(v >= 0 && v < 1<<23) {
		return gb
	}
	return int64(math.Round(v * gib))
}

func gigabytes(bytes int64) string {
	if bytes <= 0 {
		return ""
	}
	text := strconv.FormatFloat(float64(bytes)/gib, 'f', 2, 64)
	return strings.ReplaceAll(strings.TrimRight(strings.TrimRight(text, "0"), "."), ".", ",")
}

func (p *shares) addPermission(_ *live.Ctx, _ live.Args) error {
	p.Form.Permissions = append(p.Form.Permissions, right{Access: "change"})
	return nil
}

func (p *shares) removePermission(c *live.Ctx, args live.Args) error {
	if i := int(args.Int(0)); i >= 0 && i < len(p.Form.Permissions) {
		p.Form.Permissions = slices.Delete(p.Form.Permissions, i, i+1)
		c.ClearErrors()
	}
	return nil
}

func (p *shares) close(c *live.Ctx) {
	p.Editing, p.Snapshots, p.Deleting, p.Confirm, p.WithData, p.CanAdopt = "", "", "", "", false, false
	c.ClearErrors()
}

func (p *shares) cancel(c *live.Ctx, _ live.Args) error {
	p.close(c)
	return nil
}

var (
	excluded  = regexp.MustCompile(`^recycle\.exclude(\.\d+)?$`)
	scheduled = regexp.MustCompile(`^snapshots\.schedule\.(times|weekdays)(\.\d+)?$`)
)

// field is where a message of the app goes: lists are one field here, the quota is in GB.
func field(name string) string {
	if excluded.MatchString(name) {
		name = "recycle.exclude"
	} else if m := scheduled.FindStringSubmatch(name); m != nil {
		name = "snapshots." + m[1]
	} else if name == "soft_quota.size_bytes" {
		name = "soft_quota.size_gb"
	}
	return "form." + name
}

func (p *shares) save(c *live.Ctx, _ live.Args) error { return p.store(c, false) }

// adopt takes over the folder a deleted share of this name left, with its rights.
func (p *shares) adopt(c *live.Ctx, _ live.Args) error { return p.store(c, true) }

func (p *shares) store(c *live.Ctx, adopt bool) error {
	c.ClearErrors()
	for i, r := range p.Form.Permissions {
		if strings.TrimSpace(r.SID) == "" {
			c.Errors.Add(fmt.Sprintf("form.permissions.%d.sid", i), "Wähle eine Gruppe.")
		}
	}
	if len(c.Errors) > 0 || p.Editing == "" {
		return nil
	}
	body, grants := p.Form.body(), p.Form.grants()
	if p.Editing == newShare {
		name := strings.TrimSpace(p.Form.Name)
		body["name"], body["permissions"] = name, grants
		if adopt {
			body["adopt"] = true
		}
		res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: "/api/shares", Body: body, Field: field, Done: "Freigabe " + name + " angelegt."})
		if res != nil {
			p.close(c)
			return nil
		}
		p.CanAdopt = strings.Contains(c.Errors.First("form.name"), "Übernehmen") // "Der Ordner existiert bereits. Übernehmen?"
		return err
	}

	if res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: sharePath(p.Name), Body: body, Field: field}); res == nil {
		return err
	}
	done := "Freigabe " + p.Name + " gespeichert."
	if !slices.Equal(grants, p.Original) || p.Form.Propagate {
		res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: sharePath(p.Name) + "/permissions", Field: field,
			Body: map[string]any{"permissions": grants, "propagate": p.Form.Propagate}})
		if res == nil {
			return err
		}
		done = "Freigabe " + p.Name + " und ihre Rechte gespeichert."
		if res.Status == http.StatusAccepted {
			done = "Freigabe " + p.Name + " gespeichert. Die Rechte werden im Hintergrund auf alle Unterordner übertragen."
		}
	}
	c.Notice("success", done)
	p.close(c)
	return nil
}

// ---- delete ------------------------------------------------------------------------------------

func (p *shares) confirmDelete(c *live.Ctx, args live.Args) error {
	p.close(c)
	p.Deleting = args.String(0)
	return nil
}

// delete leaves folder, recycle bin and snapshots, unless the data is to go too and the name was typed.
func (p *shares) delete(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	if p.Deleting == "" {
		return nil
	}
	if p.WithData && strings.TrimSpace(p.Confirm) != p.Deleting {
		c.Errors.Add("deleteConfirm", "Zum Löschen der Daten den Namen der Freigabe genau eintippen.")
		return nil
	}
	res, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: sharePath(p.Deleting) + "?delete_data=" + ui.When(p.WithData, "1", "0"), Done: ui.When(p.WithData,
		"Freigabe "+p.Deleting+" wird mit allen Daten gelöscht.",
		"Freigabe "+p.Deleting+" entfernt. Der Ordner, der Papierkorb und die Vorgängerversionen bleiben erhalten.")})
	if res != nil {
		p.close(c)
	}
	return err
}

// ---- snapshots ---------------------------------------------------------------------------------

func (p *shares) openSnapshots(c *live.Ctx, args live.Args) error {
	p.close(c)
	p.Snapshots = args.String(0)
	return nil
}

func (p *shares) snapshotNow(c *live.Ctx, _ live.Args) error {
	if p.Snapshots == "" {
		return nil
	}
	_, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: sharePath(p.Snapshots) + "/snapshots",
		Done: "Die Sicherung von " + p.Snapshots + " läuft. Sie erscheint hier, sobald sie fertig ist."})
	return err
}

func (p *shares) deleteSnapshot(c *live.Ctx, args live.Args) error {
	if p.Snapshots == "" {
		return nil
	}
	_, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: sharePath(p.Snapshots) + modules.Path("/snapshots/%s", args.String(0)), Done: "Die Vorgängerversion wird gelöscht."})
	return err
}
