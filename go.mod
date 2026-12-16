module example/user/bibdb_manager

go 1.25.0

require (
	github.com/emersion/go-imap v1.2.1
	github.com/erikproper/lukani/go v0.0.0
	github.com/erikproper/serverconfig v0.0.0
	github.com/mattn/go-isatty v0.0.20
	github.com/udhos/equalfile v0.3.0
	golang.org/x/sys v0.42.0
	golang.org/x/text v0.29.0
	modernc.org/sqlite v1.50.1
)

require (
	github.com/dustin/go-humanize v1.0.1 // indirect
	github.com/eclipse/paho.mqtt.golang v1.5.1 // indirect
	github.com/emersion/go-message v0.15.0 // indirect
	github.com/emersion/go-sasl v0.0.0-20200509203442-7bfe0ed36a21 // indirect
	github.com/emersion/go-textwrapper v0.0.0-20200911093747-65d896831594 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/gorilla/websocket v1.5.3 // indirect
	github.com/ncruces/go-strftime v1.0.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	golang.org/x/net v0.44.0 // indirect
	golang.org/x/sync v0.20.0 // indirect
	modernc.org/libc v1.72.3 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.11.0 // indirect
)

replace github.com/erikproper/lukani/go => ../../lukani/go

replace github.com/erikproper/serverconfig => ../../serverconfig
