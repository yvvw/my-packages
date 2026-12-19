package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"yvvw/my-packages/bemfa/internal/action"
	"yvvw/my-packages/bemfa/internal/session"
)

const defaultServer = "tcp://bemfa.com:9501"

type cliDeps struct {
	newSession func(cfg session.Config) *session.Session
	actionCfg  action.Config
	logger     *slog.Logger
}

func newRootCmd(deps cliDeps) *cobra.Command {
	newSession := deps.newSession
	if newSession == nil {
		newSession = session.New
	}

	logger := deps.logger
	if logger == nil {
		logger = slog.Default()
	}

	var server string
	var token string

	rootCmd := &cobra.Command{
		Use:          "bemfa",
		SilenceUsage: true,
		CompletionOptions: cobra.CompletionOptions{
			DisableDefaultCmd: true,
		},
	}

	rootCmd.PersistentFlags().StringVarP(&server, "server", "S", defaultServer, "bemfa MQTT server address")
	rootCmd.PersistentFlags().StringVarP(&token, "token", "T", "", "bemfa MQTT access token")

	var actions []string
	subscribeCmd := &cobra.Command{
		Use:     "subscribe",
		Short:   "subscribe bemfa and exec commands",
		Example: "bemfa subscribe [--server tcp://bemfa.com:9501] --token <token> --action 'TOPIC1 WOL xx:xx:xx:xx:xx:xx [iface]' --action 'TOPIC2 WIN_SHUTDOWN'",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := validateConnectionFlags(server, token); err != nil {
				return err
			}

			actionCfg := deps.actionCfg
			if actionCfg.Logger == nil {
				actionCfg.Logger = logger
			}

			dispatcher, err := action.Parse(actions, actionCfg)
			if err != nil {
				return err
			}

			s := newSession(session.Config{
				Server: server,
				Token:  token,
				Logger: logger,
			})

			if err := s.Subscribe(cmd.Context(), dispatcher.Topics(), func(msg session.Message) {
				_ = dispatcher.Dispatch(msg.Topic)
			}); err != nil {
				return err
			}

			logger.Info("exited")
			return nil
		},
	}
	subscribeCmd.Flags().StringArrayVarP(&actions, "action", "A", nil, "bemfa actions")

	var times uint
	var topics []string
	unsubscribeCmd := &cobra.Command{
		Use:     "unsubscribe",
		Short:   "unsubscribe bemfa topics",
		Example: "bemfa unsubscribe [--server tcp://bemfa.com:9501] --token <token> --topics topic1,topic2 [--times 5]",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := validateConnectionFlags(server, token); err != nil {
				return err
			}

			s := newSession(session.Config{
				Server: server,
				Token:  token,
				Logger: logger,
			})

			return s.Unsubscribe(cmd.Context(), topics, times)
		},
	}
	unsubscribeCmd.Flags().UintVar(&times, "times", 1, "unsubscribe times")
	unsubscribeCmd.Flags().StringSliceVar(&topics, "topics", nil, "bemfa topics")

	rootCmd.AddCommand(subscribeCmd, unsubscribeCmd)
	return rootCmd
}

func validateConnectionFlags(server string, token string) error {
	if strings.TrimSpace(server) == "" {
		return errors.New("server cannot be empty")
	}
	if strings.TrimSpace(token) == "" {
		return errors.New("token cannot be empty")
	}
	return nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cmd := newRootCmd(cliDeps{
		newSession: session.New,
		logger:     slog.Default(),
	})
	if err := cmd.ExecuteContext(ctx); err != nil {
		os.Exit(1)
	}
}
