package bundle

// Windows previews share one installation directory. Pin only exact builds
// that shipped. The current build is compared directly with the source.
const Current = 35

var previews = [...]string{
	11: "fc0af15c1cca897a53f250e9f0c5caba20c4cf8c19725c562f75913d3f312fde",
	12: "3a42ef14c6e0bc4e677b098abe5afa18ba753e7195e5ebe5bd020a98768b2380",
	13: "ed61b6fe1ac1c0426be9347ac60b1ec084ffc039070f03046a5993e845ce6f70",
	14: "fd1429b5869375afb077e1db48be261121394d988f697c5bd927e3ec54698f27",
	15: "c8cdfccc9746d3ab9583c1c4f78b0b73faff718c2a8d6d1a6d498f7a437e31e5",
	16: "0515ff7c120aae817dbbfa3121a7f3575203765c77c851ab6b619a62d5f8f977",
	17: "f8ce180649bccafb0874ce3999a5e999d2a53243f03fa390c6342b1936a69fdc",
	18: "363a7f3debf033a2164be294894783ec90cd5afc6968ba4960df18eda7af3639",
	19: "9efea00dd9782d1d1b4f63ede04561ca8e6fa2bfe75caa714f5c9ec0ce3c532f",
	20: "552e93e7562862cb33cd840e0c7dc28138ab366ac43e18b030332e201ce1b093",
	21: "89962e26c0cc27d759a16b8cd9e9ac88e065f9e934bdb11e2747b9a1b731512f",
	22: "14fa78490bdb4fa59ac2fc804bacc87bcab7de76115a88e298cd2525171fe917",
	23: "b69141a4636745edfd159a6af3cb55533076c832c2297d0f63cbf5f4810ab5e6",
	24: "c8d184984c45ab0a1350e67ffe679b36f5a8112b304956470f9e958045f773f8",
	25: "bc7fff8cf3c445e1da9c36f68020feb7ba3a6dbf350e307f006ee520edb3d2a7",
	26: "53ae75f11b978cf0b2d16a3756899f72c9393808f416755a3f59789c19004ccb",
	27: "dc2ccfee5f6989898d741b523d4919ea516b47eb0b81ef6b1e2a16c3643667a2",
	28: "c8f0363d0a355308db2119fdbe7afb06dea12baa9070fc0b808bbb4563af77e3",
	29: "896e669a161a36de5b6cc5145a27b580f12693961a7226268ff990a89ee084ba",
	30: "923f443f3a139fd7ebb8ded5447785c80f3129d2faf613b1da5b4febaeb75bb4",
	31: "900afb6e47e8807a154c52333a9dd90e1c5758a9e79cea6de1224ba1af53084d",
	32: "e80c32815c5dc849ff4c0d12975313c3aa901c0bc326c1c56d85fc71402f51b0",
	33: "42a9b0d9c7b10d52ee7bd8b54c15d1744bd02f7b77545f9a83d9a41b396a3261",
	34: "02b8d04ca2d308dbe172f63e1915c61be241d70cce815c59bb3076b58d3e7d5e",
}

// Previous returns the seven-file digest of a published preview or "".
func Previous(build int) string {
	if build < 11 || build >= len(previews) {
		return ""
	}
	return previews[build]
}

func Known(digest string) bool {
	if digest == "" {
		return false
	}
	for _, pin := range previews[11:] {
		if pin == digest {
			return true
		}
	}
	return false
}

// D11 and D12 need the legacy client shutdown request.
func LegacyShutdown(digest string) bool {
	return digest == Previous(11) || digest == Previous(12)
}
