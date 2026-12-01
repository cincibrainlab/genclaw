package channels

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/sipeed/picoclaw/pkg/config"
)

var discordLocalID = regexp.MustCompile(`^[0-9]+$`)

// discordLocalTransport keeps endpoint overrides scoped to this bot session.
type discordLocalTransport struct {
	base    http.RoundTripper
	api     *url.URL
	gateway string
}

func (t discordLocalTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" || req.URL.Host != "discord.com" || !strings.HasPrefix(req.URL.Path, "/api/v9/") {
		return nil, errors.New("local bot request outside Discord API")
	}
	if req.URL.Path == "/api/v9/gateway" && req.Method == http.MethodGet {
		data, _ := json.Marshal(map[string]string{"url": t.gateway})
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(data))), Request: req}, nil
	}
	clone := req.Clone(req.Context())
	u := *req.URL
	u.Scheme, u.Host = t.api.Scheme, t.api.Host
	u.Path = strings.TrimRight(t.api.Path, "/") + req.URL.Path
	u.RawPath = ""
	clone.URL = &u
	clone.Host = u.Host
	return t.base.RoundTrip(clone)
}

func configureDiscordLocalSession(session *discordgo.Session, cfg config.DiscordConfig) error {
	if !cfg.LocalDMOnly {
		if cfg.APIEndpoint != "" || cfg.GatewayURL != "" || cfg.LocalUserID != "" || cfg.LocalBotID != "" {
			return errors.New("custom Discord endpoints require local DM-only mode")
		}
		return nil
	}
	api, err := url.Parse(cfg.APIEndpoint)
	gw, gwErr := url.Parse(cfg.GatewayURL)
	if err != nil || gwErr != nil || api.Host == "" || gw.Host == "" || api.User != nil || gw.User != nil ||
		api.RawQuery != "" || gw.RawQuery != "" || api.Fragment != "" || gw.Fragment != "" ||
		api.Host != gw.Host || !discordLocalID.MatchString(cfg.LocalUserID) || !discordLocalID.MatchString(cfg.LocalBotID) ||
		cfg.LocalBotID == cfg.LocalUserID || cfg.LocalBotID == "1572071907132440576" || strings.TrimSpace(cfg.Token) == "" {
		return errors.New("invalid local DM-only bot configuration")
	}
	loopback := net.ParseIP(api.Hostname()).IsLoopback()
	if !((api.Scheme == "https" && gw.Scheme == "wss") || (loopback && api.Scheme == "http" && gw.Scheme == "ws")) {
		return errors.New("local bot endpoints require HTTPS/WSS or literal loopback")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	session.Identify.Properties.Modern = true
	session.Identify.Token = strings.TrimPrefix(session.Token, "Bot ")
	session.Client = &http.Client{Transport: discordLocalTransport{base: transport, api: api, gateway: cfg.GatewayURL}, Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return nil
}

func (c *DiscordChannel) localPersonalDM(channelID string) bool {
	if !c.config.LocalDMOnly {
		return true
	}
	if c.session == nil || !discordLocalID.MatchString(channelID) || !discordLocalID.MatchString(c.config.LocalUserID) {
		return false
	}
	ctx, cancel := context.WithTimeout(c.getContext(), 5*time.Second)
	defer cancel()
	channel, err := c.session.Channel(channelID, discordgo.WithContext(ctx))
	return err == nil && channel != nil && channel.ID == channelID && channel.GuildID == "" &&
		channel.Type == discordgo.ChannelTypeDM && len(channel.Recipients) == 1 &&
		channel.Recipients[0] != nil && channel.Recipients[0].ID == c.config.LocalUserID
}
