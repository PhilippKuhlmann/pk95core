package web

import (
	"cmp"
	"context"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/a-h/templ"

	"pk95core/internal/events"
	"pk95core/internal/live"
	"pk95core/internal/notify"
	"pk95core/internal/ui"
)

// notifications is the page "Benachrichtigungen": the channels and the form for one of them.
type notifications struct {
	server *Server

	Editing string      `live:"editing,locked"` // "" = list, "new" or the channel's id
	Form    channelForm `live:"form"`
	Saved   []string    `live:"saved,locked"` // secrets the edited channel already has

	list  []*notify.Channel
	names []ui.Option
}

// channelForm holds the fields of every kind of channel. Stored secrets never get in here.
type channelForm struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Enabled     bool     `json:"enabled"`
	MinSeverity string   `json:"min_severity"`
	Apps        []string `json:"apps"`
	Types       string   `json:"types"`

	BotToken   string `json:"bot_token"`
	ChatID     string `json:"chat_id"`
	Host       string `json:"host"`
	Port       string `json:"port"`
	Encryption string `json:"encryption"`
	Username   string `json:"username"`
	Password   string `json:"password"`
	From       string `json:"from"`
	To         string `json:"to"`
	URL        string `json:"url"`
	Topic      string `json:"topic"`
	Token      string `json:"token"`
}

// config maps the keys of a channel's configuration to the fields, for one kind of channel.
func (f *channelForm) config(kind string) map[string]*string {
	switch kind {
	case "telegram":
		return map[string]*string{"bot_token": &f.BotToken, "chat_id": &f.ChatID}
	case "email":
		return map[string]*string{"host": &f.Host, "port": &f.Port, "encryption": &f.Encryption, "username": &f.Username,
			"password": &f.Password, "from": &f.From, "to": &f.To}
	case "ntfy":
		return map[string]*string{"url": &f.URL, "topic": &f.Topic, "token": &f.Token}
	case "webhook":
		return map[string]*string{"url": &f.URL}
	}
	return nil
}

func blankChannel() channelForm {
	return channelForm{Type: "telegram", Enabled: true, MinSeverity: events.Warning, Port: "587", Encryption: "tls"}
}

var severities = []ui.Option{{Value: events.Info, Label: "Alles (ab Info)"}, {Value: events.Warning, Label: "ab Warnung"}, {Value: events.Critical, Label: "nur Kritisch"}}

func label(list []ui.Option, value string) string {
	for _, o := range list {
		if o.Value == value {
			return o.Label
		}
	}
	return value
}

func typeName(kind string) string {
	for _, t := range notify.Types {
		if t.Key == kind {
			return t.Name
		}
	}
	return kind
}

func (s *Server) registerNotifications() {
	type action = func(*notifications, *live.Ctx, live.Args) error
	live.Register(s.live, "notifications", func() *notifications { return &notifications{server: s, Form: blankChannel()} }, live.Options[*notifications]{
		Actions: map[string]action{
			"create": (*notifications).create, "edit": (*notifications).edit, "cancel": (*notifications).cancel, "save": (*notifications).save,
			"test": (*notifications).test, "toggle": (*notifications).toggle, "delete": (*notifications).delete,
		},
	})
}

func (p *notifications) Render(c *live.Ctx) (templ.Component, error) {
	var err error
	if p.list, err = p.server.Notify.Channels(c); err != nil {
		return nil, err
	}
	if p.names, err = p.server.appNames(c); err != nil {
		return nil, err
	}
	return notificationsView(p), nil
}

func (p *notifications) create(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Form, p.Saved, p.Editing = blankChannel(), nil, "new"
	return nil
}

// channel is the one an action names.
func (p *notifications) channel(ctx context.Context, id int64) (*notify.Channel, error) {
	ch, err := p.server.Notify.Channel(ctx, id)
	return ch, notFound(err)
}

func (p *notifications) edit(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	ch, err := p.channel(c, args.Int(0))
	if err != nil {
		return err
	}
	p.Form, p.Saved = blankChannel(), nil
	for key, field := range p.Form.config(ch.Type) {
		value, secret := ch.Config[key], slices.Contains(notify.Secrets, key)
		switch {
		case !secret:
			*field = value
		case value != "":
			p.Saved = append(p.Saved, key)
		}
	}
	slices.Sort(p.Saved)
	p.Form.Name, p.Form.Type, p.Form.Enabled, p.Form.MinSeverity = ch.Name, ch.Type, ch.Enabled, ch.MinSeverity
	p.Form.Apps, p.Form.Types = ch.Apps, strings.Join(ch.Types, ", ")
	p.Editing = id(ch.ID)
	return nil
}

func (p *notifications) cancel(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Form, p.Saved, p.Editing = blankChannel(), nil, ""
	return nil
}

var (
	botToken = regexp.MustCompile(`^\d+:[\w-]{20,}$`)
	topic    = regexp.MustCompile(`^[\w-]+$`)
)

func webAddress(v string) bool {
	u, err := url.Parse(v)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != ""
}

func mailAddress(v string) bool {
	a, err := mail.ParseAddress(v)
	return err == nil && a.Address == v
}

func (p *notifications) save(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	if p.Editing == "" {
		return nil
	}
	ch, f := &notify.Channel{}, &p.Form
	if p.Editing != "new" {
		n, _ := strconv.ParseInt(p.Editing, 10, 64)
		var err error
		if ch, err = p.channel(c, n); err != nil {
			return err
		}
		f.Type = ch.Type // cannot be changed later
	}
	fields := f.config(f.Type)
	if fields == nil {
		c.Errors.Add("form.type", "Bitte eine Art wählen.")
		return nil
	}

	kept := func(key string) bool { return slices.Contains(notify.Secrets, key) && ch.Config[key] != "" }
	config := notify.Config{}
	for key, field := range fields {
		if config[key] = strings.TrimSpace(*field); config[key] == "" && kept(key) {
			config[key] = ch.Config[key]
		}
	}
	f.Name = strings.TrimSpace(f.Name)
	p.check(c.Errors, config)
	if len(c.Errors) > 0 {
		return nil
	}

	ch.Name, ch.Type, ch.Config, ch.Enabled, ch.MinSeverity, ch.Apps = f.Name, f.Type, config, f.Enabled, f.MinSeverity, f.Apps
	ch.Types = nil
	for _, t := range strings.Split(f.Types, ",") {
		if t = strings.TrimSpace(t); t != "" {
			ch.Types = append(ch.Types, t)
		}
	}
	text := "Kanal gespeichert."
	if ch.ID == 0 {
		text = "Kanal angelegt."
	}
	if err := p.server.Notify.Save(c, ch); err != nil {
		return err
	}
	c.Notice("success", text)
	return p.cancel(c, nil)
}

// check looks at what will be stored, so a secret that stays counts as filled in.
func (p *notifications) check(e live.Errors, config notify.Config) {
	required := func(field, name, value string, longest int) bool {
		switch n := utf8.RuneCountInString(value); {
		case n == 0:
			e.Add("form."+field, name+" fehlt.")
		case n > longest:
			e.Add("form."+field, name+": höchstens "+strconv.Itoa(longest)+" Zeichen.")
		default:
			return true
		}
		return false
	}
	wrong := func(bad bool, field, text string) {
		if bad {
			e.Add("form."+field, text)
		}
	}
	required("name", "Name", p.Form.Name, 100)
	wrong(label(severities, p.Form.MinSeverity) == p.Form.MinSeverity, "min_severity", "Bitte eine Stufe wählen.")
	wrong(utf8.RuneCountInString(p.Form.Types) > 500, "types", "Höchstens 500 Zeichen.")
	switch p.Form.Type {
	case "telegram":
		if required("bot_token", "Bot-Token", config["bot_token"], 255) {
			wrong(!botToken.MatchString(config["bot_token"]), "bot_token", "So sieht ein Bot-Token aus: 123456:ABC-…")
		}
		required("chat_id", "Chat-ID", config["chat_id"], 100)
	case "email":
		required("host", "SMTP-Server", config["host"], 255)
		port, err := strconv.Atoi(config["port"])
		wrong(err != nil || port < 1 || port > 65535, "port", "Ein Port von 1 bis 65535.")
		wrong(!slices.Contains([]string{"tls", "ssl", "none"}, config["encryption"]), "encryption", "Bitte eine Verschlüsselung wählen.")
		wrong(len(config["username"]) > 255, "username", "Höchstens 255 Zeichen.")
		wrong(len(config["password"]) > 500, "password", "Höchstens 500 Zeichen.")
		for field, name := range map[string]string{"from": "Absender", "to": "Empfänger"} {
			if required(field, name, config[field], 255) {
				wrong(!mailAddress(config[field]), field, name+": eine E-Mail-Adresse wie admin@example.de.")
			}
		}
	case "ntfy":
		wrong(config["url"] != "" && !webAddress(config["url"]), "url", "Eine Adresse mit http:// oder https://.")
		if required("topic", "Topic", config["topic"], 100) {
			wrong(!topic.MatchString(config["topic"]), "topic", "Nur Buchstaben, Ziffern, _ und -")
		}
		wrong(len(config["token"]) > 255, "token", "Höchstens 255 Zeichen.")
	case "webhook":
		if required("url", "URL", config["url"], 500) {
			wrong(!webAddress(config["url"]), "url", "Eine Adresse mit http:// oder https://.")
		}
	}
}

func (p *notifications) test(c *live.Ctx, args live.Args) error {
	ch, err := p.channel(c, args.Int(0))
	if err != nil {
		return err
	}
	if err := p.server.Notify.Test(c, ch); err != nil {
		c.Notice("error", err.Error())
		return nil
	}
	c.Notice("success", "Testnachricht gesendet.")
	return nil
}

func (p *notifications) toggle(c *live.Ctx, args live.Args) error {
	ch, err := p.channel(c, args.Int(0))
	if err != nil {
		return err
	}
	return p.server.Notify.Enable(c, ch.ID, !ch.Enabled)
}

func (p *notifications) delete(c *live.Ctx, args live.Args) error {
	ch, err := p.channel(c, args.Int(0))
	if err != nil {
		return err
	}
	if err := p.server.Notify.Delete(c, ch.ID); err != nil {
		return err
	}
	c.Notice("success", "Kanal gelöscht.")
	return nil
}

// secretHelp is the line below a secret: how to keep the stored one, else text.
func (p *notifications) secretHelp(key, text string) string {
	if slices.Contains(p.Saved, key) {
		return "Gespeichert – leer lassen, um ihn zu behalten"
	}
	return text
}

// filter is the line that says what a channel gets.
func (p *notifications) filter(ch *notify.Channel) string {
	names := make([]string, 0, len(ch.Apps))
	for _, a := range ch.Apps {
		names = append(names, label(p.names, a))
	}
	text := label(severities, ch.MinSeverity) + " · " + cmp.Or(strings.Join(names, ", "), "alle Apps")
	if len(ch.Types) > 0 {
		text += " · " + strings.Join(ch.Types, ", ")
	}
	return text
}
