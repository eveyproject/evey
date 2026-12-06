---
source_sha: cc6049a270c153b2e8f7a5a159bcd50a7e5bae488b5abc5f913c699e36b841cb
reviewed: true
---
# HDR और Dolby Vision { #hdr-and-dolby-vision }

**कम शब्दों में:**

- **HDR** ऐसी तस्वीर है जिसमें चमकीले हिस्से ज़्यादा चमकदार और रंग ज़्यादा
  गहरे होते हैं, आम तस्वीर (जिसे **SDR** कहते हैं) के मुकाबले। Dolby Vision
  HDR का ही एक प्रकार है। HDR के लिए ऐसी स्क्रीन चाहिए जो उसे दिखा सके।
- HDR स्क्रीन पर, Android या Android TV ऐप के साथ (और ऐसे डिवाइस पर जो HEVC
  डिकोड करता हो), आपको असली HDR तस्वीर मिलती है, जब तक कोई और चीज़ बदलाव को
  मजबूर न करे।
- किसी भी ऐसी स्क्रीन पर जो HDR नहीं है, सर्वर तस्वीर को SDR में बदल देता है। यह
  जानबूझकर है: SDR स्क्रीन पर दिखाया गया HDR धूसर और फीका दिखता है। SDR डिस्प्ले
  पर वेब ब्राउज़र को SDR मिलता है; जो ब्राउज़र HDR डिस्प्ले बताता है और HEVC डिकोड
  करता है, वह HDR10 और HLG रखता है।
- Dolby Vision उस स्क्रीन तक पहुँचता है जो उसे घोषित करती है, Android TV ऐप या
  Android फ़ोन ऐप के ज़रिए। बाकी हर HDR स्क्रीन को वह HDR10 तस्वीर मिलती है जो टाइटल के नीचे मौजूद
  होती है, जब वह मौजूद हो। देखें [Dolby Vision](#dolby-vision)।
- HDR को SDR में बदलना वह सबसे भारी काम है जो प्रोसेसर कर सकता है। ग्राफ़िक्स
  कार्ड मदद करता है: देखें
  [हार्डवेयर एक्सेलेरेशन](../administration/hardware-acceleration.md)।

इस पेज का बाकी हिस्सा हर स्थिति समझाता है: असली तस्वीर, ऐसा दोबारा एन्कोड जो
HDR रखता है, या SDR में बदलाव। प्लेबैक के आम नियम
[Evey प्लेबैक का तरीका कैसे चुनता है](how-playback-is-decided.md) में हैं।

## हर डिवाइस पर आपको क्या दिखेगा { #what-you-will-see-by-device }

| आपकी स्क्रीन | क्या पहुँचता है |
| --- | --- |
| Android TV या Android फ़ोन पर HDR स्क्रीन, HEVC डिकोडर के साथ | असली HDR10 या HLG, बिना बदले, जब तक कोई और चीज़ (बिटरेट, रिज़ॉल्यूशन, तस्वीर में जोड़ा गया उपशीर्षक) दोबारा एन्कोड को मजबूर न करे। |
| एक ब्राउज़र | SDR डिस्प्ले पर SDR में बदली हुई तस्वीर। जब ब्राउज़र HDR डिस्प्ले बताता है (`dynamic-range: high`) और HEVC डिकोड करता है, तो HDR10 और HLG रखे जाते हैं। Dolby Vision टाइटल के लिए देखें [Dolby Vision](#dolby-vision)। |
| एक कास्ट रिसीवर | वही, जो रिसीवर ने अपनी स्क्रीन के बारे में बताया: देखें [Chromecast पर कास्ट करना](casting.md)। |
| कहीं भी SDR स्क्रीन | SDR में बदली हुई तस्वीर। |

SDR स्क्रीन पर HDR को बिना बदले दिखाने से रंग फीके और धूसर आते हैं, इसलिए सर्वर
इसे कभी नहीं भेजता। Android ऐप हर प्लेबैक शुरू होने पर डिस्प्ले को जाँचते हैं,
सिर्फ़ इंस्टॉल के समय एक बार नहीं: किसी बॉक्स में HDR टेलीविज़न लगाने का असर अगले
टाइटल, ट्रैक बदलने या क्वालिटी बदलने पर होता है।

## असली तस्वीर कब रखी जाती है { #when-the-original-is-kept }

HDR10 या HLG वीडियो जैसा है वैसा तब भेजा जाता है जब प्लेयर बताए कि उसकी स्क्रीन
HDR दिखाती है और वह कोडेक डिकोड करता है, और कोई दूसरा कारण (बिटरेट,
रिज़ॉल्यूशन, कंटेनर) दोबारा एन्कोड की माँग न करे।

## जब वीडियो को फिर भी दोबारा एन्कोड करना पड़े { #when-the-video-must-be-re-encoded-anyway }

बिटरेट की सीमा, रिज़ॉल्यूशन की सीमा, या तस्वीर में जोड़ना पड़ने वाला उपशीर्षक,
किसी HDR सोर्स को दोबारा एन्कोड करने पर मजबूर कर सकता है। तब HDR रखा जाता है,
अगर ये सारी बातें सच हों:

- प्लेयर HDR स्क्रीन बताता है और HEVC डिकोड करता है;
- सर्वर में एक ग्राफ़िक्स कार्ड है जिसने अपने माप के दौरान साबित किया है कि वह
  HDR के साथ HEVC 10-बिट एन्कोड करता है;
- वह कार्ड इस स्ट्रीम के लिए उपलब्ध है।

नतीजा HEVC 10-बिट होता है, जिसमें सोर्स की HDR जानकारी (BT.2020 रंग, PQ या
HLG ट्रांसफ़र) साथ आती है। HDR10+ का डायनामिक मेटाडेटा साथ नहीं आता: इस रास्ते
पर HDR10+ वाला टाइटल HDR10 के रूप में चलता है।

जब इनमें से कोई शर्त पूरी नहीं होती, तो प्रोसेसर या कार्ड एन्कोड करने से पहले
तस्वीर को टोन-मैप करके SDR में बदल देता है। तब स्ट्रीम जानकारी में **HDR को
SDR में बदला गया (टोन-मैपिंग)** दिखता है।

अगर असली तस्वीर भेजी जा सकती थी, लेकिन सर्वर अभी उसे कॉपी के रूप में नहीं दे
सकता (जैसे, उसका सीक इंडेक्स अभी बन रहा है), तो वीडियो ऐसे कार्ड पर HDR रखते
हुए दोबारा एन्कोड होता है, और स्ट्रीम जानकारी में **कॉपी उपलब्ध नहीं, री-एन्कोड
में HDR बरकरार** दिखता है।

## जब स्क्रीन SDR हो { #when-the-screen-is-sdr }

जो प्लेयर HDR स्क्रीन नहीं बताता, उसे टोन-मैप की हुई SDR तस्वीर मिलती है। टोन
मैपिंग ग्राफ़िक्स कार्ड पर चलती है अगर उसने साबित किया हो कि वह यह कर सकता है
(जैसे, OpenCL के साथ VAAPI), नहीं तो प्रोसेसर पर: अगर ffmpeg बिल्ड में SIMD के
लिए बेहतर बनाया गया फ़िल्टर (AVX2) है तो उससे, नहीं तो एक पोर्टेबल फ़िल्टर चेन से।

!!! note "नोट"
    प्रोसेसर पर टोन मैपिंग सबसे महँगा ट्रांसकोड है। सर्वर HDR के लिए
    रिज़ॉल्यूशन की एक अलग सीमा नापता है, जो आम तौर पर कम होती है, इसलिए उसी
    मशीन पर HDR टाइटल, SDR टाइटल से कम रिज़ॉल्यूशन पर बदला जा सकता है। देखें
    [ट्रांसकोडिंग](transcoding.md#the-server-measures-itself)।

## Dolby Vision { #dolby-vision }

प्लेयर अपनी स्क्रीन के बारे में दो अलग बातें बताता है: वह HDR दिखाती है या
नहीं, और वह Dolby Vision दिखाती है या नहीं। Evey कभी पहली बात से दूसरी का
अंदाज़ा नहीं लगाता: जो स्क्रीन सिर्फ़ HDR10 संभालती है, उसे Dolby Vision भेजने से
रंग गलत आते हैं। आज Android TV ऐप और Android फ़ोन ऐप Dolby Vision घोषित करते
हैं, स्क्रीन जो बताती है उसके आधार पर; ब्राउज़र और कास्ट रिसीवर सिर्फ़ HDR घोषित
करते हैं।

क्या भेजा जाता है, यह ट्रैक की प्रोफ़ाइल पर निर्भर है:

| Dolby Vision प्रोफ़ाइल | Dolby Vision घोषित करने वाली स्क्रीन | दूसरी HDR स्क्रीन | SDR स्क्रीन |
| --- | --- | --- | --- |
| **8.1** (HDR10 के साथ चलने वाली बेस लेयर) | जैसा है वैसा रखा जाता है, और Dolby Vision के रूप में घोषित किया जाता है। | HDR10 की तरह माना जाता है: ऊपर के नियम लागू होते हैं, असली तस्वीर रखी जा सकती है। | टोन-मैप करके SDR में। |
| **7** (UHD Blu-ray, दो लेयर) | प्रोफ़ाइल 8.1 के रूप में कॉपी: एन्हांसमेंट लेयर हटा दी जाती है, हर तस्वीर का Dolby Vision मेटाडेटा रखा जाता है। स्ट्रीम जानकारी: **प्रोफ़ाइल 8.1 में बदला गया, बिना री-एन्कोड के**। | सिर्फ़ उसकी HDR10 बेस लेयर कॉपी होती है। स्ट्रीम जानकारी: **केवल HDR10 बेस लेयर भेजी गई, बिना री-एन्कोड के**। | टोन-मैप करके SDR में। |
| **5** (कोई HDR10 बेस लेयर नहीं) | टोन-मैप करके SDR में। | टोन-मैप करके SDR में। | टोन-मैप करके SDR में। |

प्रोफ़ाइल 7 का ट्रैक उस Matroska फ़ाइल से कॉपी होता है जिसका सीक इंडेक्स पता
हो। MP4 फ़ाइल से, या जब तक इंडेक्स बन रहा हो, उसकी बेस लेयर दोबारा एन्कोड की
जाती है: HEVC 10-बिट में HDR रखते हुए, जब सर्वर के पास ऐसा एन्कोडर हो (स्ट्रीम
जानकारी: **Dolby Vision बेस लेयर पुनः एन्कोड (HDR बरकरार)**), वरना टोन-मैप करके
SDR में।

HDR10+ मेटाडेटा, जब टाइटल में हो, बेस लेयर में रहता है और इनमें से हर कॉपी से
बिना छुए गुज़रता है।

अगर डिवाइस प्रोफ़ाइल 8.1 की स्ट्रीम डिकोड नहीं कर पाता, तो ऐप टाइटल को एक बार
फिर माँगता है, Dolby Vision घोषित किए बिना, और HDR10 बेस लेयर चलाता है।

## क्या हुआ, यह जाँचना { #checking-what-happened }

**स्ट्रीम जानकारी** वीडियो का फ़ैसला दिखाती है और, कारणों में, टोन मैपिंग या रखा
गया HDR। टोन-मैप करने वाला हर रास्ता इसे वहाँ दिखाता है, एक अपवाद के साथ: जब
स्ट्रीम शुरू होते समय ग्राफ़िक्स कार्ड पूरी तरह व्यस्त हो, तो स्ट्रीम जानकारी तैयार होने के
बाद स्ट्रीम प्रोसेसर पर चली जाती है। **एडमिन → अभी चल रहा है** असल में
इस्तेमाल हुआ बैकएंड दिखाता है।

<!-- sources
decision: internal/app/transcoding/decision.go - evaluateVideo (hdr_tonemapping_needed, dovi_profile81_copy, dovi_base_layer_copy, dovi_base_layer, DoViBaseLayerServable, doViBaseLayerIsHDR10)
profile 7 copy and its fallback: internal/app/transcoding/playback_plan_resolver.go - settleDoViBaseLayer, matroskaSource ; internal/adapters/driven/mkvgo/ondemand.go - buildPlan (DolbyVisionToProfile81, DolbyVisionToBaseLayer) ; internal/adapters/driving/http/transcode_ondemand.go - planDolbyVision, stampOfPlan ; tests: internal/app/transcoding/playback_plan_resolver_dovi_test.go
dolby vision announced: internal/app/transcoding/manifest_generator.go (CopySupplementalCodecs) ; internal/adapters/driving/http/transcode_ondemand.go - buildHybridMaster
who declares Dolby Vision: frontend/packages/media-caps/src/displayHdr.ts - displaySupportsDolbyVision ; frontend/packages/client/src/native/displayHdr.ts - probeDisplayDolbyVision ; frontend/apps/tv/src/hooks/usePlaySession.ts, frontend/apps/mobile/src/hooks/usePlaySession.ts (probeDolbyVision) ; frontend/packages/client/src/native/deviceCodecs.ts - getDeviceDolbyVisionSupport ; internal/adapters/driving/http/client_capabilities.go - dvQuerySupported
retry without Dolby Vision: frontend/packages/client/src/native/playSession.ts - refuseDolbyVision ; frontend/packages/client/src/native/playerErrorDiag.ts - videoDecoderFailure ; frontend/apps/tv/app/(auth)/player/[id].tsx, frontend/apps/mobile/app/(auth)/player/[id].tsx (native_dolby_vision_refused)
re-encode with HDR kept, copy unavailable: internal/app/transcoding/playback_plan_resolver.go - Decide (hdr_copy_unavailable) ; internal/app/transcoding/resolver_route.go - naturalRoute, passthroughWanted, hwTonemapWanted
hdr signalling carried: internal/adapters/driven/ffmpeg/hls_args_hw.go - hwHDRPassthroughArgs (no HDR10+ metadata)
dovi copy rule: internal/app/transcoding/copy_eligibility.go (dovi_profile, DoViBLCompat)
who declares an HDR screen: frontend/packages/client/src/native/displayHdr.ts - probeDisplayHdr ; frontend/packages/client/src/native/playSession.ts (supportsHdr) ; frontend/apps/web/src/cast-receiver/receiverLogic.ts (hdr=1) ; frontend/packages/client/src/web/codec.ts - canDisplayHdr (dynamic-range: high)
tonemapx, software HDR ceiling: internal/adapters/driven/ffmpeg/tonemapx.go ; internal/pkg/hdr/hdr.go ; docs/adr/0017-software-hdr-tonemap-delivery-resolution.md
tests: internal/app/transcoding/route_golden_test.go ; internal/app/transcoding/route_tonemap_report_test.go
labels: i18n player.streamInfo.reason.* ; player.streamInfo.doviProfile81Copy, doviBaseLayerCopy ; admin.nowPlaying
plain opening: rules below ; tone mapping cost: internal/app/transcoding/calibration_service.go (separate HDR ceiling)
-->
