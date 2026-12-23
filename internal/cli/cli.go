// Package cli runs the commands of f1.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"f1-cli/internal/analysis"
	"f1-cli/internal/clierr"
	"f1-cli/internal/f1api"
	"f1-cli/internal/fetch"
	"f1-cli/internal/render"
)

const usage = `F1のレースを振り返るCLI

使い方:
  f1 next                  次のレースの日程(日本時間)
  f1 standings             ドライバーとチームのランキング
  f1 result [GP]           レース結果
  f1 strategy [GP]         全員のタイヤ戦略(2023年以降)
  f1 pace <A> <B> [GP]     2人のペース比較(2023年以降)

GPには名前、開催地、サーキット、今年のラウンド番号を指定できます。
省略すると、終わったレースのうち最新のものを使います。

オプション:
  --year <年>   シーズンを指定(next以外)
  --json        JSONで出力
  --version     バージョンを表示
  --help        この説明を表示

例:
  f1 strategy monza
  f1 pace VER NOR suzuka --year 2024
`

const seeHelp = "使い方は f1 --help で確認できます"

const firstSeason = 1950

// Env is what a command needs from the outside world.
type Env struct {
	Client  *fetch.Client
	Now     func() time.Time
	Stdout  io.Writer
	Stderr  io.Writer
	Style   render.Style
	Version string
}

// options are the arguments that follow the name of a command.
type options struct {
	json bool
	year int // 0 if not given
	args []string
}

// app is one run of f1.
type app struct {
	Env
	jolpica *f1api.Jolpica
	openF1  *f1api.OpenF1
}

// Run runs the command in args and returns its exit code: 1 for a failure, 2
// for incorrect usage, and 130 if ctx was cancelled, as shells do for Ctrl-C.
func Run(ctx context.Context, args []string, env Env) int {
	a := &app{env, f1api.NewJolpica(env.Client, env.Now), f1api.NewOpenF1(env.Client, env.Now)}
	err := a.run(ctx, args)
	var ce *clierr.Error
	switch {
	case err == nil:
		return 0
	case ctx.Err() != nil:
		fmt.Fprintln(env.Stderr, "中断しました")
		return 130
	case errors.As(err, &ce):
		fmt.Fprintln(env.Stderr, "エラー: "+ce.Message)
		if ce.Hint != "" {
			fmt.Fprintln(env.Stderr, ce.Hint)
		}
		return ce.ExitCode
	default:
		fmt.Fprintln(env.Stderr, "予期しないエラー:", err)
	}
	return 1
}

func (a *app) run(ctx context.Context, args []string) error {
	name := "help"
	if len(args) > 0 {
		name, args = args[0], args[1:]
	}
	var command func(context.Context, options) error
	takesYear := true
	switch name {
	case "help", "--help", "-help", "-h":
		return a.print(usage)
	case "version", "--version", "-version":
		return a.print("f1 " + a.Version + "\n")
	case "next":
		command, takesYear = a.next, false
	case "standings":
		command = a.standings
	case "result":
		command = a.result
	case "strategy":
		command = a.strategy
	case "pace":
		command = a.pace
	default:
		return clierr.Usage(fmt.Sprintf("「%s」というコマンドはありません", name), seeHelp)
	}
	o, err := parse(name, args, takesYear)
	if errors.Is(err, flag.ErrHelp) {
		return a.print(usage)
	}
	if err != nil {
		return err
	}
	return command(ctx, o)
}

// parse reads options before, between and after the other arguments. The flag
// package on its own stops at the first argument that is not an option.
func parse(name string, args []string, takesYear bool) (options, error) {
	var o options
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.BoolVar(&o.json, "json", false, "")
	if takesYear {
		flags.IntVar(&o.year, "year", 0, "")
	}
	for {
		if err := flags.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return o, err
			}
			return o, clierr.Usage("オプションが正しくありません: "+err.Error(), seeHelp)
		}
		args = flags.Args()
		if len(args) == 0 {
			break
		}
		o.args = append(o.args, args[0])
		args = args[1:]
	}
	yearGiven := false
	flags.Visit(func(f *flag.Flag) { yearGiven = yearGiven || f.Name == "year" })
	if yearGiven && o.year < firstSeason {
		return o, clierr.Usage(fmt.Sprintf("--year には%d以降の年を指定してください", firstSeason), seeHelp)
	}
	return o, nil
}

func noArguments(command string, o options) error {
	if len(o.args) > 0 {
		return clierr.Usage(fmt.Sprintf("f1 %s に「%s」は指定できません", command, strings.Join(o.args, " ")), seeHelp)
	}
	return nil
}

func (a *app) next(ctx context.Context, o options) error {
	if err := noArguments("next", o); err != nil {
		return err
	}
	race, season, err := a.nextRace(ctx)
	if err != nil {
		return err
	}
	if o.json {
		return a.printJSON(struct {
			Race *f1api.Race `json:"race"`
		}{race})
	}
	return a.print(render.Next(race, season, a.Style))
}

// nextRace returns the first race that is not over. If there is none, it
// returns the season whose calendar is missing.
func (a *app) nextRace(ctx context.Context) (*f1api.Race, int, error) {
	now := a.Now()
	season := f1api.CurrentYear(now)
	for {
		races, err := a.jolpica.Calendar(ctx, season)
		if err != nil || len(races) == 0 {
			return nil, season, err
		}
		for _, r := range races {
			if !r.Finished(now) {
				return &r, season, nil
			}
		}
		season++
	}
}

func (a *app) standings(ctx context.Context, o options) error {
	if err := noArguments("standings", o); err != nil {
		return err
	}
	season := o.year
	if season == 0 {
		season = f1api.CurrentYear(a.Now())
	}
	drivers, err := a.jolpica.DriverStandings(ctx, season)
	if o.year == 0 {
		noneYet := err == nil && len(drivers) == 0
		if noneYet {
			a.note(fmt.Sprintf("%d年のランキングはまだないため、%d年のランキングを表示します", season, season-1))
		}
		if noneYet || a.useLastSeason(ctx, "ランキング", err) {
			season--
			drivers, err = a.jolpica.DriverStandings(ctx, season)
		}
	}
	if err != nil {
		return err
	}
	if len(drivers) == 0 {
		return clierr.New(fmt.Sprintf("%d年のランキングはまだありません", season), "")
	}
	constructors, err := a.jolpica.ConstructorStandings(ctx, season)
	if err != nil {
		return err
	}
	if o.json {
		return a.printJSON(struct {
			Season       int                 `json:"season"`
			Drivers      []f1api.StandingRow `json:"drivers"`
			Constructors []f1api.StandingRow `json:"constructors"`
		}{season, drivers, constructors})
	}
	return a.print(render.Standings(season, drivers, constructors, a.Style))
}

func (a *app) result(ctx context.Context, o options) error {
	race, err := a.race(ctx, o.args, o.year)
	if err != nil {
		return err
	}
	rows, err := a.jolpica.Results(ctx, race)
	if err != nil {
		return err
	}
	if o.json {
		return a.printJSON(struct {
			Race f1api.Race        `json:"race"`
			Rows []f1api.ResultRow `json:"rows"`
		}{race, rows})
	}
	return a.print(render.Result(race, rows, a.Style))
}

func (a *app) strategy(ctx context.Context, o options) error {
	race, session, err := a.session(ctx, o.args, o.year)
	if err != nil {
		return err
	}
	var (
		drivers  []f1api.Driver
		stints   []f1api.Stint
		results  []f1api.SessionResult
		messages []f1api.RaceControlMessage
	)
	err = together(
		load(ctx, session, a.openF1.Drivers, &drivers),
		load(ctx, session, a.openF1.Stints, &stints),
		load(ctx, session, a.openF1.Results, &results),
		load(ctx, session, a.openF1.RaceControl, &messages))
	if err != nil {
		return err
	}
	s := analysis.BuildStrategy(drivers, stints, results, messages)
	if o.json {
		return a.printJSON(struct {
			Race f1api.Race `json:"race"`
			analysis.Strategy
		}{race, s})
	}
	return a.print(render.Strategy(race, s, a.Style))
}

func (a *app) pace(ctx context.Context, o options) error {
	if len(o.args) < 2 {
		return clierr.Usage("比較する選手を2人指定してください", "例: f1 pace VER NOR monza")
	}
	race, session, err := a.session(ctx, o.args[2:], o.year)
	if err != nil {
		return err
	}
	// Check the names first: the other data takes much longer to download.
	entered, err := a.openF1.Drivers(ctx, session)
	if err != nil {
		return err
	}
	first, err := analysis.FindDriver(entered, o.args[0])
	if err != nil {
		return err
	}
	second, err := analysis.FindDriver(entered, o.args[1])
	if err != nil {
		return err
	}
	var (
		laps     []f1api.Lap
		stints   []f1api.Stint
		messages []f1api.RaceControlMessage
	)
	err = together(
		load(ctx, session, a.openF1.Laps, &laps),
		load(ctx, session, a.openF1.Stints, &stints),
		load(ctx, session, a.openF1.RaceControl, &messages))
	if err != nil {
		return err
	}
	p, err := analysis.BuildPace(first, second, laps, stints, messages)
	if err != nil {
		return err
	}
	if o.json {
		return a.printJSON(struct {
			Race f1api.Race `json:"race"`
			analysis.Pace
		}{race, p})
	}
	return a.print(render.Pace(race, p, a.Style))
}

// load returns a function that stores the result of get in to.
func load[T any](ctx context.Context, s f1api.Session, get func(context.Context, f1api.Session) (T, error), to *T) func() error {
	return func() (err error) {
		*to, err = get(ctx, s)
		return err
	}
}

// together runs tasks at the same time and returns the first error in their
// order.
func together(tasks ...func() error) error {
	errs := make([]error, len(tasks))
	var wg sync.WaitGroup
	for i, task := range tasks {
		wg.Go(func() { errs[i] = task() })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// session finds the race named by the remaining arguments, on both APIs.
func (a *app) session(ctx context.Context, words []string, year int) (f1api.Race, f1api.Session, error) {
	if year != 0 {
		if err := f1api.CheckSeason(year); err != nil {
			return f1api.Race{}, f1api.Session{}, err
		}
	}
	race, err := a.race(ctx, words, year)
	if err != nil {
		return race, f1api.Session{}, err
	}
	session, err := a.openF1.RaceSession(ctx, race)
	return race, session, err
}

// race finds the race named by the remaining arguments of a command.
func (a *app) race(ctx context.Context, words []string, year int) (f1api.Race, error) {
	calendar := func(ctx context.Context, y int) ([]f1api.Race, error) {
		races, err := a.jolpica.Calendar(ctx, y)
		if year == 0 && y == f1api.CurrentYear(a.Now()) && a.useLastSeason(ctx, "日程", err) {
			return nil, nil
		}
		return races, err
	}
	return f1api.ResolveRace(ctx, calendar, strings.Join(words, " "), year, a.Now(), a.note)
}

// useLastSeason reports whether to do without this season's data after err, and
// tells the user. Until the first race there is little in it, so being offline
// must not hide the last season, which may be saved.
func (a *app) useLastSeason(ctx context.Context, what string, err error) bool {
	if err == nil || ctx.Err() != nil || !f1api.OffSeason(a.Now()) {
		return false
	}
	year := f1api.CurrentYear(a.Now())
	a.note(fmt.Sprintf("%d年の%sを取得できないため、%d年のデータを使います(%v)", year, what, year-1, err))
	return true
}

// note tells the user something about the output, without becoming part of it.
func (a *app) note(message string) { fmt.Fprintln(a.Stderr, "注意: "+message) }

func (a *app) print(s string) error {
	_, err := io.WriteString(a.Stdout, s)
	return err
}

func (a *app) printJSON(v any) error {
	e := json.NewEncoder(a.Stdout)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	return e.Encode(v)
}
