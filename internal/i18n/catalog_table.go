package i18n

// tableCatalog holds the seating messages: the host's table label on the
// edit page, the guest's "Your table" line and the door page's table. It is
// merged into catalog at start (see catalog_host.go), so TestCatalogComplete
// checks it too.
var tableCatalog = map[Lang]map[string]string{
	EN: {
		"table.yours":      "Your table:",
		"door.table":       "Table {table}",
		"table.edit.title": "Table",
		"table.edit.label": "Table name or number (optional)",
		"table.edit.hint":  "Up to {max} characters, e.g. T5. The guest sees it once they say they are coming, and door staff see it at check-in. Leave empty for no table.",
		"table.edit.save":  "Save table",
		"table.edit.saved": "Table saved.",
		"err.table":        "The table is too long ({max} characters at most) or has characters that are not allowed.",
	},
	MS: {
		"table.yours":      "Meja anda:",
		"door.table":       "Meja {table}",
		"table.edit.title": "Meja",
		"table.edit.label": "Nama atau nombor meja (pilihan)",
		"table.edit.hint":  "Paling banyak {max} aksara, cth. T5. Tetamu melihatnya selepas mereka mengesahkan hadir, dan petugas pintu melihatnya semasa daftar masuk. Biarkan kosong jika tiada meja.",
		"table.edit.save":  "Simpan meja",
		"table.edit.saved": "Meja telah disimpan.",
		"err.table":        "Nama meja terlalu panjang (paling banyak {max} aksara) atau ada aksara yang tidak dibenarkan.",
	},
	ZH: {
		"table.yours":      "您的桌号：",
		"door.table":       "桌号 {table}",
		"table.edit.title": "桌号",
		"table.edit.label": "桌名或桌号（可选）",
		"table.edit.hint":  "最多 {max} 个字符，例如 T5。宾客确认出席后可以看到；门口工作人员签到时也会看到。没有桌号请留空。",
		"table.edit.save":  "保存桌号",
		"table.edit.saved": "桌号已保存。",
		"err.table":        "桌号太长（最多 {max} 个字符）或含有不允许的字符。",
	},
}
