package cli

import (
	"os"
	"strings"
)

func oneConnectionMessage() string {
	lang := cliLang()
	if msg, ok := oneConnectionText[lang]; ok {
		return msg
	}
	return oneConnectionText["en"]
}

func cliLang() string {
	for _, key := range []string{"NETSHIFT_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		raw := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
		if raw == "" || raw == "c" || raw == "posix" {
			continue
		}
		raw = strings.ReplaceAll(raw, "_", "-")
		code := strings.Split(raw, ".")[0]
		code = strings.Split(code, "-")[0]
		if _, ok := oneConnectionText[code]; ok {
			return code
		}
	}
	return "en"
}

var oneConnectionText = map[string]string{
	"en": "One connection, no backup yet. Plug in a phone with USB tethering, connect an Ethernet cable, or add a second Wi-Fi adapter.",
	"he": "חיבור אחד, עדיין אין גיבוי. חברו טלפון בשיתוף USB, כבל רשת, או מתאם Wi-Fi נוסף.",
	"ar": "اتصال واحد، ولا يوجد احتياطي بعد. صِل هاتفاً عبر ربط USB، أو كابل إيثرنت، أو محول Wi-Fi ثانياً.",
	"ru": "Одно подключение, резерва пока нет. Подключите телефон по USB, Ethernet-кабель или второй Wi-Fi адаптер.",
	"es": "Una conexión, todavía sin respaldo. Conecta un teléfono por USB, un cable Ethernet o un segundo adaptador Wi-Fi.",
	"pt": "Uma ligação, ainda sem reserva. Ligue um telemóvel por USB, um cabo Ethernet ou um segundo adaptador Wi-Fi.",
	"fr": "Une connexion, pas encore de secours. Branchez un téléphone en USB, un câble Ethernet ou un second adaptateur Wi-Fi.",
	"de": "Eine Verbindung, noch kein Backup. Schließen Sie ein Telefon per USB-Tethering, ein Ethernet-Kabel oder einen zweiten WLAN-Adapter an.",
	"zh": "当前只有一个连接，还没有备用线路。请用 USB 共享网络连接手机，或插入网线，或添加第二个 Wi-Fi 网卡。",
}
