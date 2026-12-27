// Package config reads the server's settings from the environment.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/mail"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"workbench/internal/secrets"
)

// Config holds the server's settings.
type Config struct {
	DatabaseURL       string
	ListenAddr        string
	OpenSignUp        bool   // anyone may create an account, not only the first person
	PublicURL         string // where people open the page, without a slash at the end
	PreviousPublicURL string // former origin of links in messages
	// OnlyPublicURL refuses requests to any other address than PublicURL.
	OnlyPublicURL bool
	SourceURL     string // where the source of a changed program is. Empty means ours
	Mail          Mail
	// SecretsKey encrypts secrets in the database.
	SecretsKey secrets.Text
	// AILocalServices are the addresses in a private network that AI services may have.
	AILocalServices []netip.AddrPort
	// ToolsLocalAddresses are the same for connected tools.
	ToolsLocalAddresses []netip.AddrPort
	Files               Files
	// TrustedProxies are the programs in front of the server that say truthfully who the visitor is.
	TrustedProxies []netip.Prefix
}

// Files says where uploaded files are. Without a Folder, nobody can upload any.
type Files struct {
	Folder string
	Limit  int64 // bytes that all of them together may have
}

// Mail says how to send email. Without a Server, there is no email.
type Mail struct {
	Server         string // name and port
	User, Password string // may both be empty
	From           string // the sender's address
}

// Load reads the settings through lookup, which is os.LookupEnv in the real program.
func Load(lookup func(string) (string, bool)) (Config, error) {
	getenv := func(name string) string { value, _ := lookup(name); return value }
	config := Config{
		DatabaseURL: getenv("DATABASE_URL"),
		ListenAddr:  getenv("LISTEN_ADDR"),
	}
	if config.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is not set. Use a Postgres address like postgres://localhost/workngn")
	}
	if config.ListenAddr == "" {
		config.ListenAddr = "127.0.0.1:8080" // only this computer can connect
	}
	switch getenv("OPEN_SIGN_UP") {
	case "", "false":
	case "true":
		config.OpenSignUp = true
	default:
		return Config{}, errors.New("OPEN_SIGN_UP must be true or false")
	}
	var err error
	if config.PublicURL, err = publicURL("PUBLIC_URL", getenv("PUBLIC_URL")); err != nil {
		return Config{}, err
	}
	if before := getenv("PREVIOUS_PUBLIC_URL"); before != "" {
		if config.PreviousPublicURL, err = publicURL("PREVIOUS_PUBLIC_URL", before); err != nil {
			return Config{}, err
		}
		current, _ := url.Parse(config.PublicURL)
		if current.Scheme != "https" {
			return Config{}, errors.New("when changing the address, set PUBLIC_URL to the new https address, like https://chat.example.com")
		}
		host := strings.TrimSuffix(current.Hostname(), ".")
		if strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback() {
			return Config{}, errors.New("PUBLIC_URL points to this computer. Replace localhost or the loopback address with the server name that everyone can reach")
		}
	}
	switch getenv("ONLY_PUBLIC_URL") {
	case "", "false":
	case "true":
		if config.PublicURL == "" {
			return Config{}, errors.New("ONLY_PUBLIC_URL is true, but PUBLIC_URL is not set. Set the address where people open the page, like https://chat.example.com")
		}
		config.OnlyPublicURL = true
	default:
		return Config{}, errors.New("ONLY_PUBLIC_URL must be true or false")
	}
	if config.SourceURL, err = sourceURL(getenv("SOURCE_URL")); err != nil {
		return Config{}, err
	}
	config.Mail = Mail{
		Server: getenv("MAIL_SERVER"), User: getenv("MAIL_USER"), Password: getenv("MAIL_PASSWORD"), From: getenv("MAIL_FROM"),
	}
	if err := config.checkMail(); err != nil {
		return Config{}, err
	}
	if config.SecretsKey, err = secretsKey(getenv("SECRETS_KEY"), getenv("SECRETS_KEY_FILE")); err != nil {
		return Config{}, err
	}
	if config.AILocalServices, err = localAddresses(getenv, "AI_LOCAL_SERVICES"); err != nil {
		return Config{}, err
	}
	if config.ToolsLocalAddresses, err = localAddresses(getenv, "TOOLS_LOCAL_ADDRESSES"); err != nil {
		return Config{}, err
	}
	if config.TrustedProxies, err = trustedProxies(getenv("TRUSTED_PROXIES")); err != nil {
		return Config{}, err
	}
	limit, set := lookup("FILES_LIMIT_GB")
	if set && limit == "" {
		return Config{}, errors.New("FILES_LIMIT_GB is empty. Set a limit like 10 or leave it out")
	}
	if config.Files, err = filesFrom(getenv("FILES_FOLDER"), limit); err != nil {
		return Config{}, err
	}
	return config, nil
}

// secretsKey takes the key itself or reads it from a file. Every program that the server starts can
// see the server's environment, but there it finds only the name of the file.
func secretsKey(key, file string) (secrets.Text, error) {
	setting := "SECRETS_KEY"
	if file != "" {
		if key != "" {
			return secrets.Text{}, errors.New("SECRETS_KEY and SECRETS_KEY_FILE are both set. Leave one of them out")
		}
		setting = "SECRETS_KEY_FILE"
		content, err := os.ReadFile(file)
		if err != nil {
			// Without the value, because somebody may have put the key itself there.
			if problem, ok := errors.AsType[*fs.PathError](err); ok {
				err = problem.Err
			}
			return secrets.Text{}, fmt.Errorf("can't read SECRETS_KEY_FILE: %w. It must be the name of a file that holds the key", err)
		}
		key = string(content)
	} else if key == "" {
		return secrets.Text{}, nil
	}
	text := secrets.NewText(key)
	if err := secrets.NewBox(text).Problem(); err != nil {
		return secrets.Text{}, errors.New(setting + " is invalid. Use a key from server new-secrets-key")
	}
	return text, nil
}

func filesFrom(folder, limit string) (Files, error) {
	if folder == "" {
		if limit != "" {
			return Files{}, errors.New("FILES_FOLDER is not set, but FILES_LIMIT_GB is. Set a folder like /var/lib/workngn/files too")
		}
		return Files{}, nil
	}
	if limit == "" {
		limit = "10"
	}
	number, err := strconv.ParseInt(limit, 10, 64)
	if err != nil || number < 1 || number > 1_000_000 {
		return Files{}, errors.New("FILES_LIMIT_GB must be a whole number from 1 to 1000000, like 10")
	}
	return Files{Folder: folder, Limit: number << 30}, nil
}

// localAddresses reads addresses like 192.168.1.20:11434, with commas between them. Names aren't
// allowed, because a name can point somewhere else tomorrow.
func localAddresses(getenv func(string) string, name string) (list []netip.AddrPort, err error) {
	value := getenv(name)
	if value == "" {
		return nil, nil
	}
	for text := range strings.SplitSeq(value, ",") {
		address, err := netip.ParseAddrPort(strings.TrimSpace(text))
		if err != nil || address.Port() == 0 || address.Addr().Zone() != "" || address.Addr().Unmap().IsUnspecified() {
			return nil, errors.New(name + " must be numeric addresses with a port, like 192.168.1.20:11434, with commas between them")
		}
		list = append(list, netip.AddrPortFrom(address.Addr().Unmap(), address.Port()))
	}
	return list, nil
}

// trustedProxies reads addresses and networks like 127.0.0.1 and 172.16.0.0/12, with commas between them.
// Trusting everyone is refused, because then every visitor could invent an address.
func trustedProxies(value string) (list []netip.Prefix, err error) {
	if value == "" {
		return nil, nil
	}
	for text := range strings.SplitSeq(value, ",") {
		text = strings.TrimSpace(text)
		network, err := netip.ParsePrefix(text)
		if address, single := netip.ParseAddr(text); single == nil && address.Zone() == "" {
			address = address.Unmap()
			network, err = netip.PrefixFrom(address, address.BitLen()), nil
		}
		if err != nil || network.Bits() == 0 || network != network.Masked() || network.Addr().Is4In6() {
			return nil, errors.New("TRUSTED_PROXIES must be numeric addresses or networks, like 127.0.0.1 or 172.16.0.0/12, with commas between them")
		}
		list = append(list, network)
	}
	return list, nil
}

// publicURL checks the address and removes a slash at the end. The error doesn't repeat the
// address, because someone may have put a password in it.
func publicURL(name, value string) (string, error) {
	if value == "" {
		return "", nil
	}
	address, err := url.Parse(strings.TrimSuffix(value, "/"))
	if err != nil || address.Hostname() == "" || (address.Port() == "" && strings.HasSuffix(address.Host, ":")) ||
		(address.Port() != "" && !validPort(address.Port())) || (address.Scheme != "https" && address.Scheme != "http") ||
		address.String() != address.Scheme+"://"+address.Host {
		return "", errors.New(name + " must look like https://chat.example.com, with nothing after the name and port")
	}
	return address.String(), nil
}

// sourceURL may have a path, unlike the address of the page. Everyone sees it, so it can't hold a password.
func sourceURL(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	address, err := url.Parse(value)
	if err != nil || address.Hostname() == "" || address.User != nil || (address.Port() != "" && !validPort(address.Port())) || (address.Scheme != "https" && address.Scheme != "http") {
		return "", errors.New("SOURCE_URL must look like https://git.example.com/our-workngn, without a password. A port must be from 1 to 65535")
	}
	return address.String(), nil
}

func validPort(port string) bool {
	number, err := strconv.ParseUint(port, 10, 16) // 16 bits end at 65535, the highest port
	return err == nil && number > 0
}

// hostLabel is one part of a name. Names of containers may have a "_".
var hostLabel = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9_-]{0,61}[a-zA-Z0-9])?$`)

func mailHost(name string) bool {
	if ip, err := netip.ParseAddr(name); err == nil {
		return ip.Zone() == "" || hostLabel.MatchString(ip.Zone())
	}
	name = strings.TrimSuffix(name, ".")
	if len(name) > 253 || strings.Trim(name, "0123456789.-") == "" {
		return false
	}
	for label := range strings.SplitSeq(name, ".") {
		if !hostLabel.MatchString(label) {
			return false
		}
	}
	return true
}

// checkMail finds half-finished mail settings. The errors never repeat a value.
func (c Config) checkMail() error {
	if c.Mail == (Mail{}) {
		return nil
	}
	name, port, err := net.SplitHostPort(c.Mail.Server)
	if err != nil || !mailHost(name) || !validPort(port) {
		return errors.New("MAIL_SERVER must be a name and a port from 1 to 65535, like smtp.example.com:587, without spaces")
	}
	if _, err := mail.ParseAddress(c.Mail.From); err != nil {
		return errors.New("MAIL_FROM must be an email address like team@example.com. Emails are sent from it")
	}
	if (c.Mail.User == "") != (c.Mail.Password == "") {
		return errors.New("MAIL_USER and MAIL_PASSWORD belong together. Set both or neither")
	}
	if c.PublicURL == "" {
		return errors.New("PUBLIC_URL is not set. Set the address for links in emails, like https://chat.example.com")
	}
	return nil
}
