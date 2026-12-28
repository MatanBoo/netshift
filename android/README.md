# netshift Android status display

Lightweight native companion for a spare Android phone that stays on USB tethering next to a Linux `netshift` server.

- Package: `io.github.matanboo.netshift`
- minSdk 21 (Android 5.0+), targetSdk 34, universal APK (32-bit and 64-bit)
- Kotlin + AndroidX AppCompat, `HttpURLConnection`, and `org.json`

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
3. Save. The dashboard polls `/api/v1/status` every 2s and `/api/v1/history` every 10s.

See the root README section **Android Status Display App (APK)** for Galaxy A12 install steps.
