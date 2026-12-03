//go:build !windows && !js

package main

import "errors"

func openLocalTarget(string, string, string, string) error {
	return errors.New("当前平台暂不支持打开本地仓库")
}
