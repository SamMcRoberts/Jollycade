module jollycade

go 1.24

replace golang.org/x/sys => github.com/golang/sys v0.28.0

require (
	github.com/go-ole/go-ole v1.3.0
	github.com/jchv/go-webview2 v0.0.0-20260205173254-56598839c808
	github.com/saltosystems/winrt-go v0.0.0-20261016124014-b298124d7472
	golang.org/x/sys v0.1.0
)

require github.com/jchv/go-winloader v0.0.0-20250406163304-c1995be93bd1 // indirect
