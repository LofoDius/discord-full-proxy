package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
)

const serviceName = "DiscordFullProxy"

// Squirrel's Update.exe is shared by many programs. Match it by Discord's directory.
const processRules = `Discord.exe;DiscordPTB.exe;DiscordCanary.exe;DiscordDevelopment.exe;*\Discord\*.exe;*\DiscordPTB\*.exe;*\DiscordCanary\*.exe;*\DiscordDevelopment\*.exe`

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	root := filepath.Dir(exe)
	path := filepath.Join(root, "config", "settings.json")
	if len(os.Args) != 2 {
		return errors.New("usage: FullDrover.exe configure|check|run|service")
	}
	switch os.Args[1] {
	case "configure":
		return configure(path)
	case "configure-stdin":
		s, err := decodeSettings(os.Stdin)
		if err != nil {
			return err
		}
		return checkAndSaveSettings(path, s)
	case "check":
		s, err := readSettings(path)
		if err != nil {
			return err
		}
		return checkProxy(s, true)
	case "run":
		stop, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
		defer cancel()
		stopEngine, err := startEngine(root, path, log.Print, true)
		if err != nil {
			return err
		}
		defer stopEngine()
		log.Print("Discord routing is active. Ctrl+C to stop.")
		<-stop.Done()
		return nil
	case "service":
		return svc.Run(serviceName, droverService{root, path})
	case "register-eventlog":
		return eventlog.InstallAsEventCreate(serviceName, eventlog.Error|eventlog.Warning|eventlog.Info)
	default:
		return errors.New("usage: FullDrover.exe configure|check|run|service")
	}
}

func configure(path string) error {
	current, err := readSettings(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	input := bufio.NewReader(os.Stdin)
	prompt := "SOCKS5 host:port"
	if current.Address != "" {
		prompt += " [" + current.Address + "]"
	}
	fmt.Print(prompt, ": ")
	address, err := input.ReadString('\n')
	if err != nil {
		return err
	}
	address = strings.TrimSpace(address)
	if address == "" {
		address = current.Address
	}
	fmt.Print("Username (blank for no authentication): ")
	username, err := input.ReadString('\n')
	if err != nil {
		return err
	}
	s := settings{Address: address, Username: strings.TrimRight(username, "\r\n")}
	if s.Username != "" {
		s.Password, err = readPassword(input)
		if err != nil {
			return err
		}
	}
	return checkAndSaveSettings(path, s)
}

func checkAndSaveSettings(path string, s settings) error {
	if err := checkProxy(s, false); err != nil {
		return err
	}
	return saveSettings(path, s)
}

func readPassword(input *bufio.Reader) (string, error) {
	console := windows.Handle(os.Stdin.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(console, &mode); err != nil {
		return "", errors.New("enter the password in an interactive Windows console")
	}
	if err := windows.SetConsoleMode(console, mode&^windows.ENABLE_ECHO_INPUT); err != nil {
		return "", err
	}
	defer windows.SetConsoleMode(console, mode)
	fmt.Print("Password: ")
	password, err := input.ReadString('\n')
	fmt.Println()
	return strings.TrimRight(password, "\r\n"), err
}

func startEngine(root, path string, writeLog func(...any), trace bool) (func(), error) {
	s, err := readSettings(path)
	if err != nil {
		return nil, fmt.Errorf("read proxy settings: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	ip, port, err := proxyEndpoint(ctx, s)
	if err != nil {
		return nil, err
	}
	// Both the engine and its WinDivert dependency must resolve from this directory.
	mutexName, err := windows.UTF16PtrFromString(`Global\` + serviceName + "Engine")
	if err != nil {
		return nil, err
	}
	mutex, err := windows.CreateMutex(nil, false, mutexName)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		windows.CloseHandle(mutex)
		return nil, errors.New("discord-full-proxy engine is already running")
	}
	if err != nil {
		return nil, fmt.Errorf("create engine mutex: %w", err)
	}
	keepMutex := false
	defer func() {
		if !keepMutex {
			windows.CloseHandle(mutex)
		}
	}()
	dllPath := filepath.Join(root, "ProxyBridgeCore.dll")
	dll, err := windows.LoadLibraryEx(dllPath, 0, windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	if err != nil {
		return nil, fmt.Errorf("load ProxyBridgeCore.dll and WinDivert.dll: %w", err)
	}
	wanted := []string{"AddProxyConfig", "AddRule", "SetLogCallback", "Start", "Stop"}
	if trace {
		wanted = append(wanted, "SetConnectionCallback", "SetTrafficLoggingEnabled")
	}
	procs := make(map[string]uintptr, len(wanted))
	for _, name := range wanted {
		proc, err := windows.GetProcAddress(dll, "ProxyBridge_"+name)
		if err != nil {
			windows.FreeLibrary(dll)
			return nil, fmt.Errorf("load engine function %s: %w", name, err)
		}
		procs[name] = proc
	}
	// The OS releases the library at process exit. Callbacks stay valid during native shutdown.
	logCallback := syscall.NewCallback(func(message *byte) uintptr {
		writeLog(windows.BytePtrToString(message))
		return 0
	})
	syscall.SyscallN(procs["SetLogCallback"], logCallback)
	if trace {
		connectionCallback := syscall.NewCallback(func(name *byte, pid uintptr, ip *byte, port uintptr, route *byte) uintptr {
			writeLog(fmt.Sprintf("%s [%d] -> %s:%d %s", windows.BytePtrToString(name), pid,
				windows.BytePtrToString(ip), port, windows.BytePtrToString(route)))
			return 0
		})
		syscall.SyscallN(procs["SetConnectionCallback"], connectionCallback)
		syscall.SyscallN(procs["SetTrafficLoggingEnabled"], 1)
	}
	host, _ := syscall.BytePtrFromString(ip.String())
	user, _ := syscall.BytePtrFromString(s.Username)
	pass, _ := syscall.BytePtrFromString(s.Password)
	id, _, _ := syscall.SyscallN(procs["AddProxyConfig"], 1,
		uintptr(unsafe.Pointer(host)), uintptr(port), uintptr(unsafe.Pointer(user)), uintptr(unsafe.Pointer(pass)), 0)
	if id == 0 {
		return nil, errors.New("engine rejected the SOCKS5 configuration")
	}
	processes, _ := syscall.BytePtrFromString(processRules)
	all, _ := syscall.BytePtrFromString("*")
	rule, _, _ := syscall.SyscallN(procs["AddRule"],
		uintptr(unsafe.Pointer(processes)), uintptr(unsafe.Pointer(all)), uintptr(unsafe.Pointer(all)), 0,
		2, 0, id, 1) // TCP + UDP, proxy action, including localhost
	if rule == 0 {
		return nil, errors.New("engine rejected the Discord rule")
	}
	started, _, _ := syscall.SyscallN(procs["Start"])
	if started == 0 {
		return nil, errors.New("WinDivert engine failed to start (administrator access and the driver are required)")
	}
	keepMutex = true
	return func() {
		syscall.SyscallN(procs["Stop"])
		windows.CloseHandle(mutex)
	}, nil
}

type droverService struct {
	root string
	path string
}

func (d droverService) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending, WaitHint: 20000}
	events, err := eventlog.Open(serviceName)
	if err == nil {
		defer events.Close()
	}
	writeLog := func(args ...any) {
		if events != nil {
			_ = events.Info(1, fmt.Sprint(args...))
		}
	}
	stop, err := startEngine(d.root, d.path, writeLog, false)
	if err != nil {
		if events != nil {
			_ = events.Error(1, err.Error())
		}
		return true, 1
	}
	active := svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	status <- active
	for req := range requests {
		switch req.Cmd {
		case svc.Interrogate:
			status <- active
		case svc.Stop, svc.Shutdown:
			status <- svc.Status{State: svc.StopPending, WaitHint: 30000}
			stop()
			return false, 0
		}
	}
	stop()
	return false, 0
}
