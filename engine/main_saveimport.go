package main

import (
	"github.com/spf13/cobra"
	"gucooing/lolo/saveimport"
	"os"
)

func init() {
	loloCmd.AddCommand(&cobra.Command{Use: "save-import", Short: "账号备份预览与离线恢复", DisableFlagParsing: true, SilenceUsage: true, RunE: func(_ *cobra.Command, args []string) error { return saveimport.Run(args, os.Stdout) }})
}
