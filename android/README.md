# Voltr Cash (Android Widget)

Thin native Android app + Jetpack Glance home-screen widget showing your Voltr Finance cash position (`freeToSpend`, `chequing`, `cards`, `budgetLeft`, limit date, and warnings/blockers) at a glance.

## Features

- **Responsive Jetpack Glance widget:**
  - Square default (2×2): status indicator, `FREE TO SPEND` hero figure, refresh button, vertically stacked `CHQ` / `CARDS` / `BUDGET` rows, and compact footer note + timestamp.
  - Slim (2×1): compact single-row `FREE TO SPEND` tile.
  - Wide (4×2+): adds limit subtitle (`lowest Jan 14`), full row labels, and full warning/reason preview.
- **Freshness & offline resilience:** Caches the last `ok` cash position locally. When the API returns `needs_update`, the last known figure stays visible dimmed alongside the top blocker (`reasons[0].message`).
- **Keystore-encrypted API key:** Stores the bearer token encrypted with AES-256-GCM in the Android Keystore (`SecretBox`). Pair with the optional `VOLTR_READONLY_API_KEY` server env var so your phone never holds the read/write key.
- **Background refresh:** Uses WorkManager (`15m`, `30m`, or `60m`) plus an on-widget tap-to-refresh button. Tapping the widget opens your Voltr Finance web dashboard.

## Build & Install

Requires JDK 17+ and the Android SDK (API 35).

```sh
cd android
./gradlew testDebugUnitTest assembleDebug
adb install -r app/build/outputs/apk/debug/app-debug.apk
```
