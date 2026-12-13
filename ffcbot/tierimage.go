package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

// The tier-list image (batch 23, owner: "the tier list image which should print when people use /tierlist";
// "Mods of the server will supply the image").
//   - /mod tier-image image:<attachment> (mods of any approved server, CanModerate): a PNG, JPEG, WEBP or GIF of at
//     most 8 MB. The bot downloads it from Discord's CDN (only https://cdn.discordapp.com and media.discordapp.net),
//     checks the bytes are one of those formats, and keeps the bytes in the bot database (tier_list_image: only the
//     latest, with the uploader and time), so /tierlist still works after the upload is deleted.
//   - /mod tier-image remove:True deletes it; /tierlist goes back to the text pages.
//   - Each change goes to every server's mod log, without pings.
//   - /tierlist (no vivosaur) with an image: a public embed with the image as a file attachment
//     (image: attachment://tierlist.<ext>), the one-line caption and the credit.
// Attachments come with the slash command's resolved data: no intent is needed.

const (
	tierImageMax     = 8 << 20 // 8 MB
	tierImageCaption = "Community tier list · `/tierlist vivosaur:<name>` for one vivosaur"
	tierImageTimeout = 20 * time.Second
)

// tierImageTypes: the accepted formats (sniffed from the bytes) -> file extension.
var tierImageTypes = map[string]string{"image/png": "png", "image/jpeg": "jpg", "image/webp": "webp", "image/gif": "gif"}

var tierImageSubcommand = &discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "tier-image",
	Description: "Set the picture /tierlist shows (PNG, JPEG, WEBP or GIF, up to 8 MB)",
	Options: []*discordgo.ApplicationCommandOption{
		{Type: discordgo.ApplicationCommandOptionAttachment, Name: "image", Description: "The tier-list picture"},
		{Type: discordgo.ApplicationCommandOptionBoolean, Name: "remove", Description: "True: remove the picture (/tierlist shows the text list)"},
	}}

// tierImageName: the file name of a stored image ("tierlist.png").
func tierImageName(contentType string) string {
	ext, ok := tierImageTypes[contentType]
	if !ok {
		ext = "png"
	}
	return "tierlist." + ext
}

// TierImageEmbed: the /tierlist answer around the image file.
func TierImageEmbed(contentType string) *discordgo.MessageEmbed {
	return &discordgo.MessageEmbed{Title: tierListTitle, Description: tierImageCaption,
		Image:  &discordgo.MessageEmbedImage{URL: "attachment://" + tierImageName(contentType)},
		Footer: &discordgo.MessageEmbedFooter{Text: tierCredit}}
}

// sizeText: "1.2 MB" / "350 KB".
func sizeText(n int) string {
	if n >= 1<<20 {
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%d KB", (n+1023)/1024)
}

// discordCDN: the attachment URL is on Discord's CDN (https only).
func discordCDN(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "cdn.discordapp.com" || h == "media.discordapp.net"
}

// CheckTierImageAttachment: why an attachment can't be the tier-list image ("" = try it). The declared type and size
// are checked before the download; the bytes are checked again after.
func CheckTierImageAttachment(a *discordgo.MessageAttachment) string {
	ct := strings.ToLower(strings.TrimSpace(strings.Split(a.ContentType, ";")[0]))
	switch {
	case a.Size > tierImageMax:
		return fmt.Sprintf("That file is %s. The limit is 8 MB.", sizeText(a.Size))
	case ct != "" && tierImageTypes[ct] == "":
		return "That isn't a PNG, JPEG, WEBP or GIF image."
	case !discordCDN(a.URL):
		return "Couldn't read that attachment. Upload it again."
	}
	return ""
}

// fetchTierImage downloads an attachment: at most tierImageMax bytes, one of the accepted formats by its content.
// msg is the private answer when it fails.
func (b *Bot) fetchTierImage(ctx context.Context, a *discordgo.MessageAttachment) (data []byte, contentType, msg string) {
	client := b.cdn
	if client == nil {
		client = &http.Client{Timeout: tierImageTimeout}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err != nil {
		return nil, "", "Couldn't read that attachment. Upload it again."
	}
	resp, err := client.Do(req)
	if err != nil {
		log.Printf("tier image download: %v", err)
		return nil, "", "Couldn't download that image from Discord. Try again."
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Printf("tier image download: HTTP %d", resp.StatusCode)
		return nil, "", "Couldn't download that image from Discord. Try again."
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, tierImageMax+1))
	if err != nil {
		log.Printf("tier image download: %v", err)
		return nil, "", "Couldn't download that image from Discord. Try again."
	}
	if len(data) > tierImageMax {
		return nil, "", "That file is over 8 MB. The limit is 8 MB."
	}
	contentType = http.DetectContentType(data)
	if tierImageTypes[contentType] == "" || len(data) == 0 {
		return nil, "", "That isn't a PNG, JPEG, WEBP or GIF image."
	}
	return data, contentType, ""
}

// cmdTierImage: /mod tier-image image:<attachment> | remove:True (mods of any approved server).
func (b *Bot) cmdTierImage(i *discordgo.InteractionCreate, g *GuildConfig, d discordgo.ApplicationCommandInteractionData,
	opts []*discordgo.ApplicationCommandInteractionDataOption) {
	if !CanModerate(g, i.Member) {
		b.replyEphemeral(i, onlyModsText(g))
		return
	}
	if b.store == nil {
		b.replyEphemeral(i, "Couldn't save that. Try again.")
		return
	}
	var att *discordgo.MessageAttachment
	remove := false
	for _, o := range opts {
		switch {
		case o.Name == "image" && o.Type == discordgo.ApplicationCommandOptionAttachment:
			if id, ok := o.Value.(string); ok && d.Resolved != nil {
				att = d.Resolved.Attachments[id]
			}
		case o.Name == "remove" && o.Type == discordgo.ApplicationCommandOptionBoolean:
			remove, _ = o.Value.(bool)
		}
	}
	mod := i.Member.User.ID
	switch {
	case att != nil && remove:
		b.replyEphemeral(i, "Choose one: an image, or `remove:True`.")
		return
	case remove:
		ctx, cancel := b.ctx()
		defer cancel()
		ok, err := b.store.ClearTierImage(ctx)
		switch {
		case err != nil:
			log.Printf("tier image remove: %v", err)
			b.replyEphemeral(i, "Couldn't save that. Try again.")
		case !ok:
			b.replyEphemeral(i, "There is no tier-list image. `/tierlist` shows the text list.")
		default:
			b.modLogAll(ctx, fmt.Sprintf("🖼️ %s removed the tier-list image (in %s).", mention(mod), b.serverLabel(g.GuildID)))
			b.replyEphemeral(i, "Removed the tier-list image. `/tierlist` shows the text list.")
		}
		return
	case att == nil:
		b.replyEphemeral(i, "Attach the tier-list image (PNG, JPEG, WEBP or GIF, up to 8 MB), or use `remove:True`.")
		return
	}
	if why := CheckTierImageAttachment(att); why != "" {
		b.replyEphemeral(i, why)
		return
	}
	b.defer_(i, true) // the download can take longer than Discord's 3 s
	ctx, cancel := context.WithTimeout(context.Background(), tierImageTimeout+10*time.Second)
	defer cancel()
	data, ct, msg := b.fetchTierImage(ctx, att)
	if msg != "" {
		b.editReply(i, msg)
		return
	}
	if err := b.store.SetTierImage(ctx, TierImage{ContentType: ct, Data: data, UploadedBy: mod, UploadedAt: b.now()}); err != nil {
		log.Printf("tier image save: %v", err)
		b.editReply(i, "Couldn't save that. Try again.")
		return
	}
	kind := strings.ToUpper(tierImageTypes[ct])
	b.modLogAll(ctx, fmt.Sprintf("🖼️ %s set the tier-list image (%s, %s) (in %s). `/tierlist` shows it.", mention(mod), kind, sizeText(len(data)),
		b.serverLabel(g.GuildID)))
	b.editReply(i, fmt.Sprintf("Saved the tier-list image (%s, %s). `/tierlist` shows it; `/mod tier-image remove:True` takes it off.",
		kind, sizeText(len(data))))
}

// postTierImage: the public /tierlist answer with the stored image (deferred: the upload can take a moment). When
// the image can't be read after all, the text pages instead.
func (b *Bot) postTierImage(i *discordgo.InteractionCreate) {
	b.defer_(i, false)
	ctx, cancel := b.ctx()
	defer cancel()
	img, ok, err := b.store.TierImageNow(ctx)
	if err != nil || !ok {
		if err != nil {
			log.Printf("tier list image: %v", err)
		}
		rows, err := b.store.VivoTiers(ctx)
		if err != nil {
			b.replyPrivateAfterPublicDefer(i, "Couldn't read the tier list. Try again in a minute.")
			return
		}
		pages := TierListPages(rows, b.cfg().Tiers())
		if len(pages) == 0 {
			b.replyPrivateAfterPublicDefer(i, tierListEmpty)
			return
		}
		e, comps := TierListEmbed(pages, 1, i.Member.User.ID)
		if comps == nil {
			comps = []discordgo.MessageComponent{}
		}
		b.editReplyCard(i, "", e, comps)
		return
	}
	embeds := []*discordgo.MessageEmbed{TierImageEmbed(img.ContentType)}
	if _, err := b.s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Embeds: &embeds, AllowedMentions: noMentions(),
		Files: []*discordgo.File{{Name: tierImageName(img.ContentType), ContentType: img.ContentType, Reader: bytes.NewReader(img.Data)}}}); err != nil {
		log.Printf("tier list image post: %v", err)
	}
}
