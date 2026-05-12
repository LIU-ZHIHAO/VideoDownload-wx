//go:build windows

package core

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"net/url"
	"strings"
	"unsafe"
)

var (
	wininet               = windows.NewLazySystemDLL("wininet.dll")
	internetSetOptionW    = wininet.NewProc("InternetSetOptionW")
	internetOptionRefresh = uintptr(37)
	internetOptionChanged = uintptr(39)
)

func (s *SystemSetup) setProxy() error {
	if s.originalProxy == nil {
		s.originalProxy = s.currentProxyState()
	}

	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()

	err = key.SetStringValue("ProxyServer", "127.0.0.1:"+globalConfig.Port)
	if err != nil {
		return err
	}

	err = key.SetDWordValue("ProxyEnable", 1)
	if err != nil {
		return err
	}
	notifyProxyChanged()
	return nil
}

func (s *SystemSetup) unsetProxy() error {
	if s.originalProxy == nil {
		return nil
	}

	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()

	restoreState := s.restoreProxyState()
	if err := key.SetDWordValue("ProxyEnable", boolToDword(restoreState.Enabled)); err != nil {
		return err
	}
	if restoreState.Server != "" {
		if err := key.SetStringValue("ProxyServer", restoreState.Server); err != nil {
			return err
		}
	}
	if restoreState.AutoConfigURL != "" {
		if err := key.SetStringValue("AutoConfigURL", restoreState.AutoConfigURL); err != nil {
			return err
		}
	}
	s.originalProxy = nil
	notifyProxyChanged()
	return nil
}

func (s *SystemSetup) isProxySet() bool {
	state := s.currentProxyState()
	if !state.Enabled {
		return false
	}
	return strings.Contains(state.Server, "127.0.0.1:"+globalConfig.Port) || strings.Contains(state.Server, "localhost:"+globalConfig.Port)
}

func (s *SystemSetup) currentProxyState() *ProxyState {
	state := &ProxyState{}
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return state
	}
	defer key.Close()

	enabled, _, err := key.GetIntegerValue("ProxyEnable")
	if err == nil {
		state.Enabled = enabled != 0
	}
	if proxyServer, _, err := key.GetStringValue("ProxyServer"); err == nil {
		state.Server = proxyServer
	}
	if autoConfigURL, _, err := key.GetStringValue("AutoConfigURL"); err == nil {
		state.AutoConfigURL = autoConfigURL
	}
	return state
}

func boolToDword(value bool) uint32 {
	if value {
		return 1
	}
	return 0
}

func (s *SystemSetup) restoreProxyState() *ProxyState {
	if upstream := upstreamProxyState(); upstream != nil {
		return upstream
	}
	if s.originalProxy != nil {
		return s.originalProxy
	}
	return &ProxyState{}
}

func upstreamProxyState() *ProxyState {
	raw := strings.TrimSpace(globalConfig.UpstreamProxy)
	if raw == "" {
		return nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return nil
	}
	return &ProxyState{
		Enabled: true,
		Server:  parsed.Host,
	}
}

func notifyProxyChanged() {
	internetSetOptionW.Call(0, internetOptionChanged, 0, 0)
	internetSetOptionW.Call(0, internetOptionRefresh, 0, 0)
}

func (s *SystemSetup) installCert() (string, error) {
	certData, err := s.initCert()
	if err != nil {
		return "", errors.New("installCert1:" + err.Error())
	}

	block, _ := pem.Decode(certData)
	if block == nil {
		return "", errors.New("Failed to parse certificate PEM" + err.Error())
	}

	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return "", errors.New("installCert3:" + err.Error())
	}

	rootStorePtr, err := windows.UTF16PtrFromString("ROOT")
	if err != nil {
		return "", errors.New("installCert4:" + err.Error())
	}

	store, err := windows.CertOpenStore(windows.CERT_STORE_PROV_SYSTEM, 0, 0, windows.CERT_SYSTEM_STORE_LOCAL_MACHINE, uintptr(unsafe.Pointer(rootStorePtr)))
	if err != nil {
		return "", errors.New("installCert5:" + err.Error())
	}
	defer windows.CertCloseStore(store, 0)

	certContext, err := windows.CertCreateCertificateContext(windows.X509_ASN_ENCODING|windows.PKCS_7_ASN_ENCODING, &cert.Raw[0], uint32(len(cert.Raw)))
	if err != nil {
		return "", errors.New("installCert6:" + err.Error())
	}
	defer windows.CertFreeCertificateContext(certContext)
	err = windows.CertAddCertificateContextToStore(store, certContext, windows.CERT_STORE_ADD_REPLACE_EXISTING, nil)
	if err != nil {
		return "", errors.New("installCert7:" + err.Error())
	}
	return "", nil
}
