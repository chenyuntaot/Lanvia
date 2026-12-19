//go:build !desktop

package main

import (
	"context"
	"errors"
)

const desktopBuild = false

func (a app) desktop(context.Context) error {
	return errors.New("此安装包为命令行版。请从管理后台下载 Lanvia 桌面版")
}
