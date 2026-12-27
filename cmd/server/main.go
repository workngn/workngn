// Command server is the backend: it updates the database and answers requests.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/accounts"
	"workbench/internal/agents"
	"workbench/internal/ai"
	"workbench/internal/answers"
	"workbench/internal/backup"
	"workbench/internal/buildinfo"
	"workbench/internal/channels"
	"workbench/internal/computers"
	"workbench/internal/config"
	"workbench/internal/connected"
	"workbench/internal/database"
	"workbench/internal/events"
	"workbench/internal/export"
	"workbench/internal/files"
	"workbench/internal/httpapi"
	"workbench/internal/inbox"
	"workbench/internal/mail"
	"workbench/internal/messages"
	"workbench/internal/page"
	"workbench/internal/projects"
	"workbench/internal/runs"
	"workbench/internal/secrets"
	"workbench/internal/skills"
	"workbench/internal/tickets"
	"workbench/internal/workspaces"
	"workbench/web"
)

const (
	usage = "usage: server migrate|serve|reset-link EMAIL|backup|check-backup|restore|version|new-secrets-key|local [--app [--open-backup BACKUP]] POSTGRES-FOLDER|local-back POSTGRES-FOLDER|local-save-backup POSTGRES-FOLDER|local-open-backup POSTGRES-FOLDER BACKUP\n" +
		"  server backup > backup.tar\n  server restore < backup.tar"
	newKey      = "new-secrets-key"
	headerLimit = 10 * time.Second // for a visitor to send the start of a request
	bodyLimit   = 30 * time.Second // to send all of it. Nobody can hold a request open for ever
	// How long an open connection waits for the next request. A request that arrives just as we close it is lost without
	// an answer. So this is longer than the time after which runners ask again, and than proxies usually keep one open.
	idleLimit = 3 * time.Minute
)

// arguments says how many words a command needs after its name. All others need none.
var arguments = map[string]int{"reset-link": 1, "local": 1, "local-back": 1, "local-save-backup": 1, "local-open-backup": 2}

var stopLimit = 10 * time.Second // to finish everything when stopping. A test shortens it

// linkOutput gets the links that open an account. The messages go to the error output, which some
// people collect in a log, and such a link must never be in there. A test reads it.
var linkOutput io.Writer = os.Stdout

func main() {
	slog.SetDefault(httpapi.ServerLog(os.Stderr))
	// Ctrl+C or a stop request from the system ends ctx, which tells run to stop.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	context.AfterFunc(ctx, stop) // a second Ctrl+C ends the program at once
	out := os.Stderr
	if len(os.Args) == 2 && (os.Args[1] == newKey || os.Args[1] == "version") {
		out = os.Stdout // so that a script can store what it prints
	}
	os.Exit(run(ctx, os.Args[1:], os.LookupEnv, out))
}

// run does the work and returns the exit code: 0 for success, 1 for a failure, 2 for wrong use.
func run(ctx context.Context, args []string, lookup func(string) (string, bool), out io.Writer) int {
	if len(args) > 2 && args[0] == "local" && args[1] == "--app" && (len(args) == 3 || len(args) == 5 && args[2] == "--open-backup") {
		lines, open := os.Stdout, ""
		if len(args) == 5 {
			open = args[3]
		}
		os.Stdout = os.Stderr // so that nothing else can get into the lines
		if localForApp(ctx, args[len(args)-1], open, os.Stdin, lines) != nil {
			return 1
		}
		return 0
	}
	if len(args) == 0 || len(args) != 1+arguments[args[0]] {
		fmt.Fprintln(out, usage)
		return 2
	}
	var command func(context.Context, config.Config, io.Writer) error
	fail := func(err error) int {
		if err == nil {
			return 0
		}
		fmt.Fprintln(out, "error:", err)
		return 1
	}
	switch args[0] {
	case "migrate":
		command = migrate
	case "serve":
		for _, entry := range os.Environ() {
			name, _, _ := strings.Cut(entry, "=")
			if suggestion := config.Suggest(name); suggestion != "" {
				fmt.Fprintf(out, "Warning: the setting %q is unknown and does nothing. Did you mean %s?\n", name, suggestion)
			}
		}
		command = serve
	case "backup":
		command = backUp
	case "restore":
		command = restore
	case "check-backup": // it needs no settings
		return fail(checkBackup(out))
	case "local", "local-back", "local-save-backup", "local-open-backup": // they make their own settings
		return fail(onThisComputer(ctx, args, nil, out))
	case newKey:
		fmt.Fprintln(out, secrets.NewKey().Reveal()) // it needs no settings
		return 0
	case "version":
		fmt.Fprintln(out, buildinfo.Version)
		return 0
	case "reset-link":
		command = func(ctx context.Context, settings config.Config, out io.Writer) error {
			return resetLink(ctx, settings, args[1], out)
		}
	default:
		fmt.Fprintf(out, "unknown command %q\n%s\n", args[0], usage)
		return 2
	}
	settings, err := config.Load(lookup)
	if err == nil {
		err = command(ctx, settings, out)
	}
	return fail(err)
}

func migrate(ctx context.Context, settings config.Config, out io.Writer) error {
	if err := database.Migrate(ctx, settings.DatabaseURL); err != nil {
		return err
	}
	fmt.Fprintln(out, "Database is up to date.")
	return nil
}

// resetLink lets the server's administrator help someone who forgot their password. It prints
// the link once, because the database only holds a hash of its secret code.
func resetLink(ctx context.Context, settings config.Config, email string, out io.Writer) error {
	if settings.PublicURL == "" {
		return errors.New("PUBLIC_URL is not set. It is the address where people open Workngn, like https://chat.example.com, and the link starts with it")
	}
	pool, err := database.Open(ctx, settings.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	_, code, err := accounts.New(pool, settings.OpenSignUp).CreateReset(ctx, email)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "Send this link only to the person who needs a new password. It works once, for 1 hour:")
	_, err = fmt.Fprintln(linkOutput, accounts.ResetLink(settings.PublicURL, code))
	return err
}

// backUp writes to the standard output, so that the backup can go anywhere, also out of a container.
func backUp(ctx context.Context, settings config.Config, out io.Writer) error {
	if isTerminal(os.Stdout) {
		return errors.New("say where the backup belongs, for example: server backup > backup.tar")
	}
	folder, err := openFolder(settings)
	if err != nil {
		return err
	}
	report, err := backup.Write(ctx, settings.DatabaseURL, folder, os.Stdout)
	if err != nil {
		return fmt.Errorf("the backup isn't complete, so delete it: %w", err)
	}
	backupSummary(out, report, settings.Files.Folder)
	return nil
}

// checkBackup says whether a backup is whole, before somebody deletes what it replaces.
func checkBackup(out io.Writer) error {
	if isTerminal(os.Stdin) {
		return errors.New("say which backup, for example: server check-backup < backup.tar")
	}
	report, err := backup.Check(os.Stdin)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "The backup is whole. It holds the database and %s.\n", uploaded(report.Files))
	notInIt(out, report)
	return nil
}

// notInIt says which files a whole backup doesn't have. Only what is missing without a reason is a warning.
func notInIt(out io.Writer, report backup.Report) {
	if report.Missing > 0 {
		fmt.Fprintf(out, "Warning: files that were already missing when the backup was made: %d.\n", report.Missing)
	}
	if report.Deleted > 0 {
		fmt.Fprintf(out, "Files that people deleted while the backup was made, so it doesn't have them: %d.\n", report.Deleted)
	}
}

// backupSummary says "complete" only if no file is missing.
func backupSummary(out io.Writer, report backup.Report, folder string) {
	defer notInIt(out, backup.Report{Deleted: report.Deleted})
	if report.Missing > 0 {
		fmt.Fprintf(out, "The backup holds the database and %s. Some files were missing from %s.\n", uploaded(report.Files), folder)
		fmt.Fprintf(out, "The backup is missing %s.\n", uploaded(report.Missing))
		return
	}
	fmt.Fprintf(out, "The backup is complete. It holds the database and %s.\n", uploaded(report.Files))
}

func restore(ctx context.Context, settings config.Config, out io.Writer) error {
	if isTerminal(os.Stdin) {
		return errors.New("say which backup, for example: server restore < backup.tar")
	}
	return restoreFrom(ctx, settings, os.Stdin, out)
}

func restoreFrom(ctx context.Context, settings config.Config, in io.Reader, out io.Writer) error {
	folder, err := openFolder(settings)
	if err != nil {
		return err
	}
	report, err := backup.Restore(ctx, settings.DatabaseURL, folder, in)
	if err != nil {
		return err
	}
	if report.Local {
		pool, err := database.Open(ctx, settings.DatabaseURL)
		if err == nil {
			defer pool.Close()
			err = runs.StopAfterMove(ctx, pool)
		}
		if err != nil {
			return fmt.Errorf("everything was restored, but waiting runs could not be stopped. Start the server, then stop them there before connecting a computer: %w", err)
		}
		fmt.Fprintln(out, "This backup came from the app on somebody's own computer. Enter the keys for AI services and connected tools again, and connect the computer again. Agents' runs that waited or were paused are stopped. Start them again.")
	}
	fmt.Fprintf(out, "Restored the database and %s. You can start the server now.\n", uploaded(report.Files))
	notInIt(out, report)
	return nil
}

func uploaded(files int) string {
	if files == 1 {
		return "1 uploaded file"
	}
	return fmt.Sprintf("%d uploaded files", files)
}

func isTerminal(file *os.File) bool {
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// openFolder returns nil if there is no folder for files.
func openFolder(settings config.Config) (*files.Folder, error) {
	if settings.Files.Folder == "" {
		return nil, nil
	}
	return files.OpenFolder(settings.Files.Folder)
}

func serve(ctx context.Context, settings config.Config, out io.Writer) error {
	listener, err := net.Listen("tcp", settings.ListenAddr)
	if op, ok := errors.AsType[*net.OpError](err); ok && errors.Is(err, syscall.EADDRINUSE) {
		return fmt.Errorf("LISTEN_ADDR %s is already in use. Choose another port, like 127.0.0.1:8081", op.Addr)
	}
	if err != nil {
		reason := "it isn't an address with a port"
		if number, ok := errors.AsType[syscall.Errno](err); ok {
			reason = number.Error()
		}
		return fmt.Errorf("can't listen on LISTEN_ADDR: %s. Use an address of this computer, like 127.0.0.1:8080", reason)
	}
	return serveOn(ctx, listener, settings, func(people *accounts.Service) error { return announce(ctx, people, listener, settings, out) })
}

// serveOn also closes the listener.
func serveOn(ctx context.Context, listener net.Listener, settings config.Config, begin func(*accounts.Service) error) error {
	defer listener.Close()
	folder, err := openFolder(settings)
	if err != nil {
		return err
	}
	if folder != nil {
		if err := folder.CheckWritable(); err != nil {
			return err
		}
	}

	pool, err := database.Open(ctx, settings.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := database.CheckVersion(ctx, pool); err != nil {
		return err
	}

	log := events.New(pool)
	httpapi.LoadOwnState(log, pool)
	people, places := accounts.New(pool, settings.OpenSignUp), workspaces.New(pool, log)
	defer people.StopMail() // before the database closes, which waits for everyone who uses it
	if err := begin(people); err != nil {
		return err
	}
	if settings.Mail.Server != "" {
		people.SetUpMail(mail.New(settings.Mail), settings.PublicURL)
	}
	machines := computers.New(pool, log, people)
	services := ai.New(pool, log, ai.Settings{Secrets: secrets.NewBox(settings.SecretsKey), Local: settings.AILocalServices})
	context.AfterFunc(ctx, services.Stop) // an answer can take 2 minutes, and stopping only 10 seconds
	if err := services.SecretsProblem(); err != nil {
		slog.Info("nobody can connect an AI service", "reason", err)
	}
	connections := connected.New(pool, log, secrets.NewBox(settings.SecretsKey), settings.ToolsLocalAddresses)
	connections.SetUpSignIn(pageAddress(settings.PublicURL, listener.Addr()))
	context.AfterFunc(ctx, connections.Stop)
	uploads := files.New(pool, folder, settings.Files.Limit)
	if folder == nil {
		slog.Info("nobody can upload files", "reason", "FILES_FOLDER is not set")
	}
	queue := runs.New(pool, log, tickets.Rights{})
	questions := answers.New(pool, log)
	go checkOften(ctx, queue.Check, questions.Check, connections.Sweep)
	go cleanUpHourly(ctx, hourlyTasks(pool, people, places, machines, log, uploads, queue)...)
	requests := httpapi.New(pool, people, places, channels.New(pool, log), messages.New(pool, log), uploads, export.New(pool, uploads), projects.New(pool, log), tickets.New(pool, log, queue), queue, questions, machines, agents.New(pool, log, machines), skills.New(pool, log), services, connections, log, buildinfo.Version, cmp.Or(settings.SourceURL, buildinfo.Source()), settings.TrustedProxies)
	var handler http.Handler
	if settings.PreviousPublicURL != "" {
		handler, err = page.AfterMove(web.Built(), requests, settings.PublicURL, settings.PreviousPublicURL, settings.TrustedProxies)
	} else {
		handler, err = page.Handler(web.Built(), requests)
	}
	if err != nil {
		return err
	}
	if settings.OnlyPublicURL {
		if handler, err = page.OnlyAt(settings.PublicURL, handler); err != nil {
			return err
		}
	}
	// People were told that an email is coming, so send those before the database closes.
	return serveUntilStopped(ctx, listener, handler, log, people.Wait)
}

// announce says where the page is, and on a new server how the first person gets in.
func announce(ctx context.Context, people *accounts.Service, listener net.Listener, settings config.Config, out io.Writer) error {
	setupCode, err := people.RequireSetupCode(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Listening on http://%s\n", listener.Addr())
	if setupCode != "" {
		fmt.Fprintln(out, "Nobody has an account yet. Open this link to create the first one:", accounts.SetupLink(pageAddress(settings.PublicURL, listener.Addr()), setupCode))
		fmt.Fprintln(out, "If the page asks for it, this is the code. Setup code for the first person:", setupCode)
	}
	if settings.PublicURL != "" {
		fmt.Fprintln(out, "Open Workngn at PUBLIC_URL:", settings.PublicURL)
	}
	if settings.Mail.Server != "" {
		fmt.Fprintln(out, "Forgotten password links now go by email. Check MAIL_SERVER and MAIL_FROM if they don't arrive.")
	}
	return nil
}

// pageAddress is where people open the page. Without PUBLIC_URL, only this computer is known to reach it.
func pageAddress(publicURL string, listening net.Addr) string {
	if publicURL != "" {
		return publicURL
	}
	if address, ok := listening.(*net.TCPAddr); ok && address.IP.IsUnspecified() {
		return fmt.Sprintf("http://localhost:%d", address.Port)
	}
	return "http://" + listening.String()
}

// checkOften looks after the open runs of agents and the questions to them every few seconds, until ctx ends.
func checkOften(ctx context.Context, checks ...func(context.Context) error) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
		for _, check := range checks {
			if err := check(ctx); err != nil && ctx.Err() == nil && !database.Unavailable(err) {
				slog.Error("look after agents", "error", err)
			}
		}
	}
}

func hourlyTasks(pool *pgxpool.Pool, people *accounts.Service, places *workspaces.Service, machines *computers.Service, log *events.Log, uploads *files.Service, queue *runs.Service) []func(context.Context) error {
	return []func(context.Context) error{
		people.CleanUp, places.CleanUp, machines.CleanUp, log.CleanUp, uploads.CleanUp, queue.CleanUp,
		func(ctx context.Context) error { return inbox.CleanUp(ctx, pool) },
		func(ctx context.Context) error { return places.Erase(ctx, uploads.Sweep) },
	}
}

// cleanUpHourly deletes old sessions, sign-in attempts, reset links, invite links, computer codes, events, unsent files, done inbox items and
// workspaces that were deleted long ago, until ctx ends.
func cleanUpHourly(ctx context.Context, cleanUps ...func(context.Context) error) {
	// Count from startup, even when a round takes a while. A ticker drops missed hours.
	hours := time.NewTicker(time.Hour)
	defer hours.Stop()
	runCleanUps(ctx, hours.C, cleanUps)
}

func runCleanUps(ctx context.Context, hours <-chan time.Time, cleanUps []func(context.Context) error) {
	for {
		for _, cleanUp := range cleanUps {
			if err := cleanUp(ctx); err != nil && ctx.Err() == nil && !database.Unavailable(err) {
				slog.Error("clean up", "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-hours:
		}
	}
}

// serveUntilStopped answers requests until ctx ends, then finishes the ones already open.
// Live connections would never finish by themselves, so they are told to end. Then it waits for
// each finish. All of this together may take as long as stopLimit.
func serveUntilStopped(ctx context.Context, listener net.Listener, handler http.Handler, live *events.Log, finish ...func(context.Context) error) error {
	return httpapi.ServeUntilStopped(ctx, listener, newServer(handler), live, stopLimit, finish...)
}

// The limits don't end live connections. Those stop being requests once they are open.
func newServer(handler http.Handler) *http.Server {
	return &http.Server{Handler: handler, ReadHeaderTimeout: headerLimit, ReadTimeout: bodyLimit, IdleTimeout: idleLimit}
}
