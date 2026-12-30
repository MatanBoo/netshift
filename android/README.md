# netshift Android app

Native Android companion for the `netshift` daemon. The app is a full control surface for the same Web UI features, plus a one-tap fullscreen kiosk mode for a spare always-on phone.

- Package: `io.github.matanboo.netshift`
- minSdk 21 (Android 5.0+), targetSdk 34, universal APK (32-bit and 64-bit)
- Kotlin + AndroidX AppCompat, `HttpURLConnection`, and `org.json`
- Nine UI languages, including Hebrew and Arabic RTL
- Live SSE (`GET /api/v1/events`) with automatic reconnect and polling fallback
- Status stays the live dashboard. Links, Network, and Settings open as named menus; the search icon autocompletes those menu names.

## Build

```bash
./gradlew testDebugUnitTest
./gradlew assembleDebug
./gradlew assembleRelease
```

Debug APK: `app/build/outputs/apk/debug/app-debug.apk`  
Release APK: `app/build/outputs/apk/release/app-release.apk`

Release builds are signed with `keystore/netshift-sideload.jks` so later APKs install over earlier ones. That key is for sideloading only.

## First launch

1. Enter `http://<host>:8085` (LAN, USB tether gateway, or Tailscale).
2. If the Web UI password is set, enter it. The app logs in with `POST /api/v1/login` and retries automatically after HTTP 401.
3. Save. The app subscribes to `/api/v1/events` and falls back to polling `/api/v1/status`. Every control uses the same daemon HTTP API as the Web UI, so Android, browser, and CLI stay in sync.

See the root README section **Android Status Display App (APK)** for Galaxy A12 install steps.
