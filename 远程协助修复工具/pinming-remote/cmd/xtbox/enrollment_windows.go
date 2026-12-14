//go:build windows

package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/sys/windows"
	"pinming-remote/internal/elevate"
	"pinming-remote/internal/remoteassist"
)

// Set by the candidate builder only after validating the XT engine package.
var xtEngineSHA256 string

func installedXTEngine() (string, error) {
	digest, err := hex.DecodeString(xtEngineSHA256)
	if err != nil || len(digest) != sha256.Size {
		return "", errors.New("此版本尚未包含可绑定的 XT 引擎")
	}
	root, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return "", err
	}
	path := filepath.Join(root, "XTRemoteEngine", "XTRemoteEngine.exe")
	f, err := os.Open(path)
	if err != nil {
		return "", errors.New("请先安装 XT 远程组件")
	}
	defer f.Close()
	hash := sha256.New()
	if _, err = io.Copy(hash, f); err != nil || !bytes.Equal(hash.Sum(nil), digest) {
		return "", errors.New("XT 引擎校验失败")
	}
	return path, nil
}

func (a *App) BindRemoteAccountDevice() RemoteResult {
	return a.remoteOperation(func() error {
		token := a.getToken()
		if token == "" {
			return errors.New("请先登录 XT 账号")
		}
		engine, err := installedXTEngine()
		if err != nil {
			return err
		}
		if !elevate.IsElevated() {
			return errors.New("首次绑定请以管理员身份打开 XT盒子")
		}
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		defer cancel()
		command := func(flag string) *exec.Cmd {
			cmd := exec.CommandContext(ctx, engine, flag)
			cmd.Dir = filepath.Dir(engine)
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			return cmd
		}
		rawID, err := command("--get-id").Output()
		if err != nil {
			return errors.New("无法读取 XT 设备 ID")
		}
		id, err := remoteassist.ParseDeviceIDOutput(string(rawID))
		if err != nil {
			return err
		}
		var challenge remoteassist.EnrollmentChallenge
		if err = call("POST", "/api/box/remote/challenge", token, map[string]string{"device_id": id}, &challenge); err != nil {
			return err
		}
		if err = challenge.Validate(challenge.AccountID, id, time.Now()); err != nil {
			return err
		}
		if a.getToken() != token {
			return errors.New("账号已切换，请重新绑定")
		}
		body, err := json.Marshal(map[string]any{"account_id": challenge.AccountID, "device_id": id, "nonce": challenge.Nonce, "expires_at": challenge.ExpiresAt})
		if err != nil {
			return err
		}
		signer := command("--xt-sign-enrollment")
		signer.Stdin = bytes.NewReader(body)
		out, err := signer.Output()
		signature := strings.TrimSpace(string(out))
		decoded, decodeErr := base64.StdEncoding.DecodeString(signature)
		if err != nil || decodeErr != nil || len(decoded) != ed25519.SignatureSize {
			return errors.New("本机设备身份验证失败")
		}
		if a.getToken() != token {
			return errors.New("账号已切换，请重新绑定")
		}
		name, err := os.Hostname()
		if err != nil {
			return err
		}
		return call("POST", "/api/box/remote/enroll", token, map[string]string{"nonce": challenge.Nonce, "signature": signature, "name": name}, nil)
	}, "本机已绑定到当前 XT 账号")
}

func (a *App) SetRemoteSafetyPassword(password string) RemoteResult {
	return a.remoteOperation(func() error {
		if len(password) < 8 || len(password) > 128 || !utf8.ValidString(password) || strings.IndexFunc(password, unicode.IsControl) >= 0 {
			return errors.New("安全密码须为 8–128 字节，不能包含控制字符")
		}
		engine, err := installedXTEngine()
		if err != nil {
			return err
		}
		if !elevate.IsElevated() {
			return errors.New("设置本机安全密码需要以管理员身份打开 XT盒子")
		}
		ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, engine, "--xt-set-password-stdin")
		cmd.Dir = filepath.Dir(engine)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		cmd.Stdin = strings.NewReader(password)
		output, err := cmd.Output()
		if err != nil || strings.TrimSpace(string(output)) != "Done!" {
			return errors.New("XT 引擎未确认密码修改，请检查后台服务")
		}
		return nil
	}, "本机安全密码已设置")
}
