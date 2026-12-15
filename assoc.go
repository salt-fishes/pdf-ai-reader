package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const (
	pdfProgID              = "Wenshu.pdf"
	pdfApplicationName     = "文疏"
	pdfExeName             = "Wenshu.exe"
	legacyApplicationName  = "纸间"
	legacyPDFProgID        = "PaperReader.pdf"
	legacyExeName          = "PaperReader.exe"
	capabilitiesRoot       = "Wenshu"
	legacyCapabilitiesRoot = "PaperReader"
	pdfAppDescription      = "文疏 · 本地优先的 PDF 阅读器与 AI 阅读助手"
)

// PdfAssociationScope selects a per-user or machine-wide registration.
type PdfAssociationScope string

const (
	ScopeUser    PdfAssociationScope = "user"
	ScopeMachine PdfAssociationScope = "machine"
)

// PdfAssociationStatus describes how Wenshu is registered as a PDF handler.
type PdfAssociationStatus struct {
	Supported      bool                 `json:"supported"`
	Registered     bool                 `json:"registered"`
	Scope          *PdfAssociationScope `json:"scope"`
	Stale          bool                 `json:"stale"`
	IsDefault      bool                 `json:"isDefault"`
	CurrentDefault *string              `json:"currentDefault"`
	AppName        string               `json:"appName"`
}

type assocKeys struct {
	Hive             string
	ProgID           string
	Command          string
	Applications     string
	CapabilitiesRoot string
	Capabilities     string
	Registered       string
	OpenWith         string
	UserChoice       string
}

type legacyAssocKeys struct {
	ProgID           string
	Applications     string
	CapabilitiesRoot string
	Capabilities     string
}

type assocEntry struct {
	Key   string
	Value string
	Type  string
	Name  string
}

func assocKeysFor(scope PdfAssociationScope) (assocKeys, error) {
	hive := ""
	switch scope {
	case ScopeUser:
		hive = "HKCU"
	case ScopeMachine:
		hive = "HKLM"
	default:
		return assocKeys{}, errors.New("未知的注册范围")
	}
	return assocKeys{
		Hive:             hive,
		ProgID:           hive + `\Software\Classes\` + pdfProgID,
		Command:          hive + `\Software\Classes\` + pdfProgID + `\shell\open\command`,
		Applications:     hive + `\Software\Classes\Applications\` + pdfExeName,
		CapabilitiesRoot: hive + `\Software\` + capabilitiesRoot,
		Capabilities:     hive + `\Software\` + capabilitiesRoot + `\Capabilities`,
		Registered:       hive + `\Software\RegisteredApplications`,
		OpenWith:         hive + `\Software\Classes\.pdf\OpenWithProgids`,
		UserChoice:       `HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\FileExts\.pdf\UserChoice`,
	}, nil
}

func legacyKeysFor(scope PdfAssociationScope) (legacyAssocKeys, error) {
	hive := ""
	switch scope {
	case ScopeUser:
		hive = "HKCU"
	case ScopeMachine:
		hive = "HKLM"
	default:
		return legacyAssocKeys{}, errors.New("未知的注册范围")
	}
	return legacyAssocKeys{
		ProgID:           hive + `\Software\Classes\` + legacyPDFProgID,
		Applications:     hive + `\Software\Classes\Applications\` + legacyExeName,
		CapabilitiesRoot: hive + `\Software\` + legacyCapabilitiesRoot,
		Capabilities:     hive + `\Software\` + legacyCapabilitiesRoot + `\Capabilities`,
	}, nil
}

func regExePath() string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return filepath.Join(root, "System32", "reg.exe")
}

func powershellPath() string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
}

func runHiddenCommand(timeout time.Duration, name string, args ...string) (string, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = hideWindowAttr()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func regRun(args ...string) (string, error) {
	stdout, stderr, err := runHiddenCommand(10*time.Second, regExePath(), args...)
	if err != nil {
		message := strings.TrimSpace(stderr)
		if message == "" {
			message = err.Error()
		}
		return stdout, errors.New(message)
	}
	return stdout, nil
}

func regAdd(entry assocEntry) error {
	args := []string{"add", entry.Key}
	if entry.Name != "" {
		args = append(args, "/v", entry.Name)
	} else {
		args = append(args, "/ve")
	}
	typ := entry.Type
	if typ == "" {
		typ = "REG_SZ"
	}
	args = append(args, "/t", typ, "/f")
	if typ != "REG_NONE" {
		args = append(args, "/d", entry.Value)
	}
	_, err := regRun(args...)
	return err
}

func regQuery(key, name string) (string, bool) {
	args := []string{"query", key}
	if name != "" {
		args = append(args, "/v", name)
	} else {
		args = append(args, "/ve")
	}
	output, err := regRun(args...)
	if err != nil {
		return "", false
	}
	return output, true
}

var (
	regValueRe = regexp.MustCompile(`(?i)REG_(?:SZ|EXPAND_SZ|NONE)\s+(.*)$`)
	progIDRe   = regexp.MustCompile(`(?i)ProgId\s+REG_SZ\s+(\S+)`)
)

func regLastValue(output string, ok bool) string {
	if !ok || output == "" {
		return ""
	}
	lines := strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n")
	last := ""
	for _, item := range lines {
		item = strings.TrimSpace(item)
		if item == "" || strings.HasPrefix(strings.ToUpper(item), "HKEY_") {
			continue
		}
		last = item
	}
	if last == "" {
		return ""
	}
	match := regValueRe.FindStringSubmatch(last)
	if match == nil {
		return ""
	}
	return strings.TrimSpace(match[1])
}

func regProgID(output string, ok bool) string {
	if !ok || output == "" {
		return ""
	}
	match := progIDRe.FindStringSubmatch(output)
	if match == nil {
		return ""
	}
	return match[1]
}

// pdfFileIconPath returns the dedicated Explorer icon shipped next to the exe.
func pdfFileIconPath(exePath string) string {
	abs, err := filepath.Abs(exePath)
	if err != nil {
		abs = exePath
	}
	return filepath.Join(filepath.Dir(abs), "pdf-file.ico")
}

// associationEntries lists the registry entries needed for one scope, used by
// both direct and elevated installs.
func associationEntries(exePath string, scope PdfAssociationScope, fileIconPath string) ([]assocEntry, error) {
	k, err := assocKeysFor(scope)
	if err != nil {
		return nil, err
	}
	exe, err := filepath.Abs(exePath)
	if err != nil {
		exe = exePath
	}
	appIcon := exe + ",0"
	resolvedIcon, err := filepath.Abs(fileIconPath)
	if err != nil {
		resolvedIcon = fileIconPath
	}
	pdfIcon := appIcon
	if info, err := os.Stat(resolvedIcon); err == nil && !info.IsDir() {
		pdfIcon = resolvedIcon + ",0"
	}
	command := fmt.Sprintf(`"%s" "%%1"`, exe)
	return []assocEntry{
		{Key: k.ProgID, Value: "PDF 文档"},
		{Key: k.ProgID + `\DefaultIcon`, Value: pdfIcon},
		{Key: k.Command, Value: command},
		{Key: k.OpenWith, Name: pdfProgID, Type: "REG_NONE"},
		{Key: k.Applications, Value: pdfApplicationName},
		{Key: k.Applications + `\FriendlyAppName`, Value: pdfApplicationName},
		{Key: k.Applications + `\DefaultIcon`, Value: appIcon},
		{Key: k.Applications + `\shell\open\command`, Value: command},
		{Key: k.Applications + `\SupportedTypes`, Name: ".pdf", Type: "REG_NONE"},
		{Key: k.Capabilities, Name: "ApplicationName", Value: pdfApplicationName},
		{Key: k.Capabilities, Name: "ApplicationDescription", Value: pdfAppDescription},
		{Key: k.Capabilities, Name: "ApplicationIcon", Value: appIcon},
		{Key: k.Capabilities + `\FileAssociations`, Name: ".pdf", Value: pdfProgID},
		{Key: k.Registered, Name: pdfApplicationName, Value: `Software\` + capabilitiesRoot + `\Capabilities`},
	}, nil
}

// legacyAssociationKeys lists malformed keys left by older versions so every
// registration run removes them first.
func legacyAssociationKeys(scope PdfAssociationScope) ([]string, error) {
	k, err := assocKeysFor(scope)
	if err != nil {
		return nil, err
	}
	old, err := legacyKeysFor(scope)
	if err != nil {
		return nil, err
	}
	return []string{
		k.Capabilities + `\ApplicationName`,
		k.Capabilities + `\ApplicationDescription`,
		k.Capabilities + `\ApplicationIcon`,
		k.Capabilities + `\FileAssociations\.pdf`,
		k.Applications + `\SupportedTypes\.pdf`,
		old.ProgID,
		old.ProgID + `\DefaultIcon`,
		old.ProgID + `\shell\open\command`,
		old.Applications,
		old.Applications + `\FriendlyAppName`,
		old.Applications + `\DefaultIcon`,
		old.Applications + `\shell\open\command`,
		old.Applications + `\SupportedTypes`,
		old.CapabilitiesRoot,
	}, nil
}

type registrationInfo struct {
	command  string
	complete bool
}

func registrationState(scope PdfAssociationScope) registrationInfo {
	k, err := assocKeysFor(scope)
	if err != nil {
		return registrationInfo{}
	}
	commandOut, commandOK := regQuery(k.Command, "")
	command := regLastValue(commandOut, commandOK)
	nameOut, nameOK := regQuery(k.Capabilities, "ApplicationName")
	name := regLastValue(nameOut, nameOK)
	pdfOut, pdfOK := regQuery(k.Capabilities+`\FileAssociations`, ".pdf")
	progIDValue := regLastValue(pdfOut, pdfOK)
	capOut, capOK := regQuery(k.Registered, pdfApplicationName)
	capabilities := regLastValue(capOut, capOK)
	expected := strings.ToLower(`Software\` + capabilitiesRoot + `\Capabilities`)
	normalizedCaps := strings.ReplaceAll(strings.ToLower(capabilities), "/", `\`)
	complete := command != "" &&
		name != "" &&
		strings.EqualFold(progIDValue, pdfProgID) &&
		normalizedCaps == expected
	return registrationInfo{command: command, complete: complete}
}

func normalizeAssocValue(value string) string {
	trimmed := strings.TrimSpace(value)
	trimmed = strings.TrimPrefix(trimmed, `"`)
	trimmed = strings.TrimSuffix(trimmed, `"`)
	return strings.ToLower(trimmed)
}

// pdfAssociationStatus inspects the registry and reports the effective state.
func pdfAssociationStatus(exePath string) PdfAssociationStatus {
	machine := registrationState(ScopeMachine)
	user := registrationState(ScopeUser)
	var scope *PdfAssociationScope
	switch {
	case machine.complete:
		s := ScopeMachine
		scope = &s
	case user.complete:
		s := ScopeUser
		scope = &s
	case machine.command != "":
		s := ScopeMachine
		scope = &s
	case user.command != "":
		s := ScopeUser
		scope = &s
	}
	command := user.command
	if scope != nil && *scope == ScopeMachine {
		command = machine.command
	}
	stale := command != "" && !strings.Contains(normalizeAssocValue(command), normalizeAssocValue(exePath))
	userChoiceKey, _ := assocKeysFor(ScopeUser)
	out, ok := regQuery(userChoiceKey.UserChoice, "ProgId")
	currentProgID := regProgID(out, ok)
	var currentDefault *string
	if currentProgID != "" {
		value := currentProgID
		currentDefault = &value
	}
	lower := strings.ToLower(currentProgID)
	isDefault := currentProgID == pdfProgID ||
		lower == `applications\`+strings.ToLower(pdfExeName) ||
		currentProgID == legacyPDFProgID ||
		lower == `applications\`+strings.ToLower(legacyExeName)
	return PdfAssociationStatus{
		Supported:      runtime.GOOS == "windows",
		Registered:     machine.complete || user.complete,
		Scope:          scope,
		Stale:          stale,
		IsDefault:      isDefault,
		CurrentDefault: currentDefault,
		AppName:        pdfApplicationName,
	}
}

func unsupportedPdfAssociation() PdfAssociationStatus {
	return PdfAssociationStatus{
		Supported: false,
		AppName:   pdfApplicationName,
	}
}

func removeRegKey(key string) {
	_, _ = regRun("delete", key, "/f")
}

func removeRegValue(key, name string) {
	_, _ = regRun("delete", key, "/v", name, "/f")
}

const shellNotifyScript = `Add-Type -Namespace Wenshu -Name ShellNotify -MemberDefinition '[System.Runtime.InteropServices.DllImport("shell32.dll")] public static extern void SHChangeNotify(int eventId, uint flags, System.IntPtr item1, System.IntPtr item2);'; [Wenshu.ShellNotify]::SHChangeNotify(0x08000000,0,[IntPtr]::Zero,[IntPtr]::Zero)`

func notifyShellAssocChanged() {
	_, _, _ = runHiddenCommand(10*time.Second, powershellPath(), "-NoProfile", "-NonInteractive", "-Command", shellNotifyScript)
}

// registerPdfAssociation writes the per-user or machine registration directly
// (the machine scope must be run elevated).
func registerPdfAssociation(exePath string, scope PdfAssociationScope) (PdfAssociationStatus, error) {
	if _, err := os.Stat(exePath); err != nil {
		return PdfAssociationStatus{}, errors.New("找不到当前应用的可执行文件")
	}
	if runtime.GOOS != "windows" {
		return unsupportedPdfAssociation(), errors.New("只有 Windows 桌面版支持注册 PDF 打开方式。")
	}
	legacy, err := legacyAssociationKeys(scope)
	if err != nil {
		return PdfAssociationStatus{}, err
	}
	k, _ := assocKeysFor(scope)
	for _, key := range legacy {
		removeRegKey(key)
	}
	removeRegValue(k.Registered, legacyApplicationName)
	removeRegValue(k.Registered, "PaperReader")
	removeRegValue(k.OpenWith, legacyPDFProgID)
	entries, err := associationEntries(exePath, scope, pdfFileIconPath(exePath))
	if err != nil {
		return PdfAssociationStatus{}, err
	}
	for _, entry := range entries {
		if err := regAdd(entry); err != nil {
			return PdfAssociationStatus{}, fmt.Errorf("写入注册表失败：%s（%v）", entry.Key, err)
		}
	}
	notifyShellAssocChanged()
	return pdfAssociationStatus(exePath), nil
}

// removeUserPdfRegistration drops the per-user Default Apps listing after a
// machine-wide registration so Windows lists the app only once.
func removeUserPdfRegistration() error {
	k, err := assocKeysFor(ScopeUser)
	if err != nil {
		return err
	}
	old, _ := legacyKeysFor(ScopeUser)
	removeRegValue(k.Registered, pdfApplicationName)
	removeRegValue(k.Registered, legacyApplicationName)
	removeRegValue(k.Registered, "PaperReader")
	removeRegKey(k.CapabilitiesRoot)
	removeRegKey(old.CapabilitiesRoot)
	return nil
}

func removePdfAssociation(exePath string, scope PdfAssociationScope) (PdfAssociationStatus, error) {
	status := pdfAssociationStatus(exePath)
	if status.IsDefault {
		return status, errors.New("文疏当前是默认 PDF 应用，请先在 Windows 设置中改为其他应用，再移除关联。")
	}
	legacy, err := legacyAssociationKeys(scope)
	if err != nil {
		return status, err
	}
	k, err := assocKeysFor(scope)
	if err != nil {
		return status, err
	}
	for _, key := range legacy {
		removeRegKey(key)
	}
	removeRegKey(k.ProgID)
	removeRegKey(k.Applications)
	removeRegKey(k.CapabilitiesRoot)
	removeRegValue(k.Registered, pdfApplicationName)
	removeRegValue(k.Registered, legacyApplicationName)
	removeRegValue(k.Registered, "PaperReader")
	removeRegValue(k.OpenWith, pdfProgID)
	removeRegValue(k.OpenWith, legacyPDFProgID)
	return pdfAssociationStatus(exePath), nil
}

type assocRemovals struct {
	keys   []string
	values [][2]string
}

func associationRemovals(scope PdfAssociationScope) assocRemovals {
	k, _ := assocKeysFor(scope)
	old, _ := legacyKeysFor(scope)
	return assocRemovals{
		keys: []string{
			k.ProgID,
			k.Applications,
			k.CapabilitiesRoot,
			old.ProgID,
			old.Applications,
			old.CapabilitiesRoot,
		},
		values: [][2]string{
			{k.Registered, pdfApplicationName},
			{k.Registered, legacyApplicationName},
			{k.Registered, "PaperReader"},
			{k.OpenWith, pdfProgID},
			{k.OpenWith, legacyPDFProgID},
		},
	}
}

func psQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

// registryProviderPath turns HKLM\Software\... into HKLM:\Software\...
func registryProviderPath(key string) string {
	if strings.HasPrefix(strings.ToUpper(key), `HKLM\`) {
		return "HKLM:\\" + key[5:]
	}
	if strings.HasPrefix(strings.ToUpper(key), `HKCU\`) {
		return "HKCU:\\" + key[5:]
	}
	return key
}

// associationPowerShellScript builds the elevated HKLM (or HKCU) registration
// or removal script. String values go through the registry provider because
// PowerShell 5.1 mangles embedded quotes passed to reg.exe as arguments;
// REG_NONE values have no data and still use reg.exe.
func associationPowerShellScript(exePath string, scope PdfAssociationScope, mode string) string {
	k, _ := assocKeysFor(scope)
	lines := []string{
		"$ErrorActionPreference = 'Stop'",
		`$reg = Join-Path $env:SystemRoot 'System32\reg.exe'`,
	}
	if mode == "register" {
		legacy, _ := legacyAssociationKeys(scope)
		for _, key := range legacy {
			lines = append(lines, fmt.Sprintf("Remove-Item -Path %s -Recurse -Force -ErrorAction SilentlyContinue", psQuote(registryProviderPath(key))))
		}
		lines = append(lines, fmt.Sprintf("Remove-ItemProperty -Path '%s' -Name %s -Force -ErrorAction SilentlyContinue", registryProviderPath(k.Registered), psQuote(legacyApplicationName)))
		lines = append(lines, fmt.Sprintf("Remove-ItemProperty -Path '%s' -Name 'PaperReader' -Force -ErrorAction SilentlyContinue", registryProviderPath(k.Registered)))
		entries, _ := associationEntries(exePath, scope, pdfFileIconPath(exePath))
		for _, entry := range entries {
			if entry.Type == "REG_NONE" {
				args := []string{"& $reg", "add", psQuote(entry.Key)}
				if entry.Name != "" {
					args = append(args, "/v", psQuote(entry.Name))
				} else {
					args = append(args, "/ve")
				}
				args = append(args, "/t", "REG_NONE", "/f")
				lines = append(lines, strings.Join(args, " "))
				lines = append(lines, fmt.Sprintf("if ($LASTEXITCODE -ne 0) { throw %s }", psQuote("registry write failed: "+entry.Key)))
				continue
			}
			providerPath := registryProviderPath(entry.Key)
			valueName := "'(default)'"
			if entry.Name != "" {
				valueName = psQuote(entry.Name)
			}
			lines = append(lines, fmt.Sprintf("$key = %s", psQuote(providerPath)))
			lines = append(lines, "if (-not (Test-Path -Path $key)) { New-Item -Path $key -Force | Out-Null }")
			lines = append(lines, fmt.Sprintf("Set-ItemProperty -Path $key -Name %s -Value %s", valueName, psQuote(entry.Value)))
		}
		if scope == ScopeMachine {
			lines = append(lines, `$commonStartMenu = [Environment]::GetFolderPath([Environment+SpecialFolder]::CommonStartMenu)`)
			for _, name := range []string{pdfApplicationName, legacyApplicationName, "PaperReader"} {
				lines = append(lines, fmt.Sprintf("$oldCommon = Join-Path $commonStartMenu %s", psQuote(name+".lnk")))
				lines = append(lines, "if (Test-Path $oldCommon) { Remove-Item -Path $oldCommon -Force -ErrorAction SilentlyContinue }")
			}
		}
		lines = append(lines, `$startMenu = [Environment]::GetFolderPath([Environment+SpecialFolder]::StartMenu)`)
		lines = append(lines, fmt.Sprintf("$lnkPath = Join-Path $startMenu %s", psQuote(pdfApplicationName+".lnk")))
		for _, name := range []string{legacyApplicationName, "PaperReader"} {
			lines = append(lines, fmt.Sprintf("$legacyLnk = Join-Path $startMenu %s", psQuote(name+".lnk")))
			lines = append(lines, "if (Test-Path $legacyLnk) { Remove-Item -Path $legacyLnk -Force -ErrorAction SilentlyContinue }")
		}
		lines = append(lines,
			"try {",
			"  if (Test-Path $lnkPath) { Remove-Item -Path $lnkPath -Force -ErrorAction SilentlyContinue }",
			"  $ws = New-Object -ComObject WScript.Shell",
			"  $lnk = $ws.CreateShortcut($lnkPath)",
			"  $lnk.TargetPath = "+psQuote(exePath),
			"  $lnk.WorkingDirectory = "+psQuote(filepath.Dir(exePath)),
			"  $lnk.IconLocation = "+psQuote(exePath+",0"),
			"  $lnk.Save()",
			"} catch {",
			"  [Console]::Error.WriteLine('shortcut skipped: ' + $_.Exception.Message)",
			"}",
		)
	} else {
		removals := associationRemovals(scope)
		for _, key := range removals.keys {
			lines = append(lines, fmt.Sprintf("Remove-Item -Path %s -Recurse -Force -ErrorAction SilentlyContinue", psQuote(registryProviderPath(key))))
		}
		for _, pair := range removals.values {
			lines = append(lines, fmt.Sprintf("Remove-ItemProperty -Path %s -Name %s -Force -ErrorAction SilentlyContinue", psQuote(registryProviderPath(pair[0])), psQuote(pair[1])))
		}
		lines = append(lines, `$startMenu = [Environment]::GetFolderPath([Environment+SpecialFolder]::StartMenu)`)
		for _, name := range []string{pdfApplicationName, legacyApplicationName} {
			lines = append(lines, fmt.Sprintf("$lnk = Join-Path $startMenu %s", psQuote(name+".lnk")))
			lines = append(lines, "Remove-Item -Path $lnk -Force -ErrorAction SilentlyContinue")
		}
		if scope == ScopeMachine {
			lines = append(lines, `$commonStartMenu = [Environment]::GetFolderPath([Environment+SpecialFolder]::CommonStartMenu)`)
			for _, name := range []string{pdfApplicationName, legacyApplicationName, "PaperReader"} {
				lines = append(lines, fmt.Sprintf("$commonLnk = Join-Path $commonStartMenu %s", psQuote(name+".lnk")))
				lines = append(lines, "Remove-Item -Path $commonLnk -Force -ErrorAction SilentlyContinue")
			}
		}
	}
	lines = append(lines,
		"try {",
		`  Add-Type -Namespace Wenshu -Name ShellNotify -MemberDefinition '[System.Runtime.InteropServices.DllImport("shell32.dll")] public static extern void SHChangeNotify(int eventId, uint flags, System.IntPtr item1, System.IntPtr item2);'`,
		"  [Wenshu.ShellNotify]::SHChangeNotify(0x08000000,0,[IntPtr]::Zero,[IntPtr]::Zero)",
		"} catch { }",
	)
	return strings.Join(lines, "\r\n")
}

func runElevatedAssociation(exePath string, scope PdfAssociationScope, mode string) error {
	stamp := fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixMilli())
	logFile := filepath.Join(os.TempDir(), "wenshu-assoc-"+stamp+".log")
	scriptFile := filepath.Join(os.TempDir(), "wenshu-assoc-"+stamp+".ps1")
	scriptLines := strings.Split(associationPowerShellScript(exePath, scope, mode), "\r\n")
	wrapped := []string{
		"$ErrorActionPreference = 'Stop'",
		"$log = " + psQuote(logFile),
		"try {",
		"  'starting' | Set-Content -Path $log -Encoding utf8",
	}
	for _, line := range scriptLines {
		wrapped = append(wrapped, "  "+line)
	}
	wrapped = append(wrapped,
		"  'ok' | Add-Content -Path $log -Encoding utf8",
		"} catch {",
		"  ($_ | Out-String) | Add-Content -Path $log -Encoding utf8",
		"  exit 1",
		"}",
	)
	if err := os.WriteFile(scriptFile, []byte("\uFEFF"+strings.Join(wrapped, "\r\n")), 0o600); err != nil {
		return err
	}
	defer os.Remove(scriptFile)
	defer os.Remove(logFile)
	cmdLines := []string{
		"$ErrorActionPreference = 'Stop'",
		"try {",
		fmt.Sprintf(`  $p = Start-Process -FilePath powershell.exe -Verb RunAs -Wait -PassThru -ArgumentList @('-NoProfile','-ExecutionPolicy','Bypass','-File','"%s"')`, scriptFile),
		"} catch {",
		"  if ($_.Exception.NativeErrorCode -eq 1223 -or ($_.Exception.HResult -band 0xFFFF) -eq 1223) { exit 1223 }",
		"  [Console]::Error.WriteLine($_.Exception.Message)",
		"  exit 1",
		"}",
		"exit $p.ExitCode",
	}
	_, stderr, err := runHiddenCommand(120*time.Second, powershellPath(), "-NoProfile", "-Command", strings.Join(cmdLines, "\r\n"))
	if err != nil {
		message := err.Error() + " " + stderr
		lower := strings.ToLower(message)
		if strings.Contains(lower, "1223") || strings.Contains(lower, "canceled") || strings.Contains(lower, "cancelled") || strings.Contains(message, "已取消") {
			return errors.New("已取消管理员授权，未修改系统级关联。")
		}
		logText, _ := os.ReadFile(logFile)
		detail := strings.TrimSpace(string(logText))
		if detail != "" {
			detail = trimRunesFromStart(detail, 1600)
		} else {
			detail = "需要管理员权限"
			if stderr != "" {
				detail = strings.TrimSpace(stderr)
			}
		}
		return fmt.Errorf("系统级注册失败：%s", detail)
	}
	return nil
}

func trimRunesFromStart(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[len(runes)-max:])
}
