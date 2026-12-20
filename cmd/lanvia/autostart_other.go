//go:build desktop && !darwin && !windows && !linux

package main

import "errors"

func autostartEnabled() bool { return false }

func setAutostart(bool) error {
	return errors.New("当前系统暂不支持开机自启动")
}
