---
source_sha: 4ba2c3fd1d7a2aac23fd6325052fe6333c50e02fb0ae20364169cd1d3ebcadf0
reviewed: true
---
# प्लेबैक क्लाइंट लिखना { #writing-a-playback-client }

यह पेज उनके लिए है जो ऐसा ऐप लिख रहे हैं जो सर्वर का कोड पढ़े बिना Evey सर्वर से
मीडिया चलाता है: फ़ोन या टीवी ऐप, कई सर्वरों से बात करने वाला क्लाइंट, या कोई
script। यह एक प्लेबैक को उसी क्रम में दिखाता है जिसमें कॉल होते हैं, फिर उन
गड़बड़ियों की सूची देता है जिन्हें क्लाइंट को संभालना होता है, और फिर बाकी सब
जो एक पूरा क्लाइंट कॉल करता है।

दो तरह की OpenAPI फ़ाइलें इन कॉल को बताती हैं:

- [सार्वजनिक API](public/README.md) की फ़ाइलें, जो सर्वर की gRPC परिभाषाओं से
  बनती हैं: साइन-इन, प्रोफ़ाइल, लाइब्रेरी और प्लेबैक सेशन
  (`/api/v1/playback/...`);
- [streaming.swagger.json](public/streaming.swagger.json), हाथ से लिखी गई, उन
  route के लिए जिन्हें player सीधे लोड करता है: प्लेबैक का फ़ैसला, फ़ाइल, HLS और
  DASH manifest और उनके segment, सबटाइटल, trickplay, चित्र, इंट्रो के हिस्से, और
  वे जाँचें जिनसे बच्चों की प्रोफ़ाइल गुज़रती है।

दोनों एक ही स्थिरता नियम मानती हैं: कोई route या parameter अपनी जगह पर कभी हटाया नहीं जाता और न उसका नाम बदला जाता है; उसे पुराना (deprecated) चिह्नित किया जाता है और कम से कम दो
सर्वर रिलीज़ तक रखा जाता है
([ADR-0004](https://github.com/eveyproject/evey/blob/master/docs/adr/0004-proto-deprecation-strategy.md),
[ADR-0032](https://github.com/eveyproject/evey/blob/master/docs/adr/0032-streaming-routes-are-public-api.md))। जैसे ही हाथ से लिखी
फ़ाइल सर्वर के पढ़े जाने वाले route और parameter से मेल नहीं खाती, repository का
एक test फ़ेल हो जाता है।

## पूरा क्रम { #the-walkthrough }

1. साइन-इन करें, सेशन token और refresh token पाएँ।
2. प्रोफ़ाइल चुनें: खाते की प्रोफ़ाइलें देखें, refresh से बदलें।
3. लाइब्रेरी में चलाने वाला मीडिया ढूँढें।
4. `playback-info` से, डिवाइस की क्षमताओं के साथ, पूछें कि इस डिवाइस को क्या
   भेजा जाएगा।
5. उस मीडिया के लिए स्ट्रीम token बनवाएँ।
6. फ़ैसला जिस URL की ओर इशारा करे उसे खोलें: फ़ाइल (`/stream`) या HLS master
   (`/hls/master.m3u8`)।
7. प्लेबैक सेशन खोलें, चलाते समय स्थिति बताते रहें।
8. आख़िरी स्थिति बताएँ, फिर सेशन रोकें।

नीचे का हर अनुरोध सर्वर के पते पर जाता है, जैसे `https://media.example.com`।
gateway route के अनुरोधों और जवाबों में JSON field के नाम camelCase में हैं
(`accessToken`, `mediaItemId`); `playback-info` का जवाब snake_case में है
(`play_method`), जैसा spec बताती है।

## 1. साइन-इन { #1-sign-in }

```http
POST /api/v1/auth/login
Content-Type: application/json
X-Persistent-Session: true

{"username": "alice", "password": "..."}
```

जवाब में `accessToken` (सेशन token), `refreshToken` और `user` (`user.id` के साथ)
होते हैं। हर कॉल पर सेशन token को `Authorization: Bearer <accessToken>` के रूप में
भेजें।

सेशन token थोड़े समय चलता है (15 मिनट, जब तक एडमिन ने `EVEY_JWT_ACCESS_TTL` न
बदला हो)। उसके ख़त्म होने से पहले, या 401 मिलने पर, नई जोड़ी लें:

```http
POST /api/v1/auth/refresh
Content-Type: application/json
X-Persistent-Session: true

{"refreshToken": "..."}
```

refresh token बदलता रहता है: हर जवाब में जो मिले उसे रखें और पिछला भूल जाएँ।
`X-Persistent-Session: true` वह लंबा चलने वाला refresh token माँगता है जिसे
डिवाइस ऐप रखता है (180 दिन, जब तक `EVEY_JWT_REFRESH_LONG_TTL` न बदला जाए); इस
header के बिना वह 7 दिन चलता है। बिना कीबोर्ड वाला टीवी इसकी जगह Quick Connect से
साइन-इन कर सकता है (`user.swagger.json` में `/api/v1/auth/quick-connect/...`)।

सेशन token एक JWT है। उसकी सामग्री बताती है कि वह किस प्रोफ़ाइल के लिए काम करता है
(`profile_id`) और कब ख़त्म होता है (`exp`); क्लाइंट इन्हें पढ़ सकता है, पर इसकी
ज़रूरत कभी नहीं पड़ती।

## 2. प्रोफ़ाइल चुनना { #2-pick-the-profile }

साइन-इन खाते की डिफ़ॉल्ट प्रोफ़ाइल चालू करता है। चुनाव देने के लिए प्रोफ़ाइलें
देखें:

```http
GET /api/v1/users/{userId}/profiles
Authorization: Bearer <accessToken>
```

हर प्रोफ़ाइल बताती है कि वह बच्चों की प्रोफ़ाइल है या नहीं (`isKids`) और उस पर PIN
है या नहीं (`hasPin`)। बदलने के लिए प्रोफ़ाइल की id के साथ refresh करें:

```http
POST /api/v1/auth/refresh
Content-Type: application/json

{"refreshToken": "...", "profileId": "prf-..."}
```

नया सेशन token उसी प्रोफ़ाइल के लिए काम करता है: लाइब्रेरी क्या दिखाती है, क्या
चलाया जा सकता है और प्रगति कहाँ सहेजी जाती है, यह सब उसी पर निर्भर है।

**पाबंदी वाली प्रोफ़ाइल छोड़ने के लिए PIN चाहिए।** बच्चों की प्रोफ़ाइल (या पैरेंटल
कंट्रोल और PIN वाली प्रोफ़ाइल) से कम पाबंदी वाली प्रोफ़ाइल पर जाना 403 और संदेश
*Parental PIN required to switch to this profile* के साथ मना होता है, जब तक
अनुरोध में सबूत न हो। लक्ष्य प्रोफ़ाइल का PIN माँगें, फिर:

```http
POST /api/v1/profiles/{targetProfileId}/parental/verify-pin
Authorization: Bearer <accessToken>
Content-Type: application/json

{"pin": "1234"}
```

जवाब `{"valid": false}` है, या `{"valid": true, "pinToken": "..."}`। `profileId` के
साथ `"pinToken": "..."` लगाकर refresh दोबारा करें। सबूत थोड़े समय का होता है: इसे
तुरंत इस्तेमाल करें। ग़लत PIN पर हर प्रोफ़ाइल के लिए रोक लगती है; सीमा पार होने पर
जवाब 429 `errors.auth.too_many_attempts` होता है। बच्चों की प्रोफ़ाइल पर जाने के लिए
PIN नहीं चाहिए।

पाबंदी वाली प्रोफ़ाइल पर जाने से पहले बने स्ट्रीम token भी रद्द हो जाते हैं: पिछली
प्रोफ़ाइल में player को दिया गया URL काम करना बंद कर देता है। नए बनवाएँ (चरण 5)।

**खुले रहने का समय।** बच्चों की प्रोफ़ाइल के लिए समय तय हो सकता है। उस पर जाना किसी
भी समय हो जाता है; उसके समय के बाहर, उसके लिए किए गए कॉल फिर 403 और इस body के
साथ जवाब देते हैं (gateway route पर `message` प्रोफ़ाइल की भाषा में अनुवादित होता
है), और प्लेबैक route `X-Evey-Error: profile_closed` header जोड़ते हैं।
`reason: PROFILE_CLOSED` पर भरोसा करें, जो दोनों में होता है:

```json
{
  "code": 7,
  "message": "errors.profile.closed",
  "details": [{
    "@type": "type.googleapis.com/google.rpc.ErrorInfo",
    "reason": "PROFILE_CLOSED",
    "domain": "evey",
    "metadata": {"profile_id": "prf-...", "next_open": "2026-01-01T17:00:00Z"}
  }]
}
```

प्रोफ़ाइल बंद रहते हुए भी कुछ कॉल जवाब देते हैं: refresh (दूसरी प्रोफ़ाइल पर जाने के
लिए), साइन-आउट, मौजूदा उपयोगकर्ता (`GET /api/v1/users/me`) और प्रोफ़ाइल सूची,
अवतार, `verify-pin`, `GET /api/v1/profiles/{id}/schedule` (समय, `access.open`,
`access.nextOpen`) और `{"pin": "..."}` के साथ
`POST /api/v1/profiles/{id}/schedule/unlock` (खाते की किसी भी वयस्क प्रोफ़ाइल का PIN
इसे तब तक खोल देता है जब तक उसके कार्यक्रम का अगला समय शुरू न हो)। इस तरह क्लाइंट बता
सकता है कि प्रोफ़ाइल फिर कब खुलेगी, किसी अभिभावक को उसे खोलने दे सकता है, या प्रोफ़ाइल
चुनने पर लौट सकता है। समय ख़त्म होने के पल जो जवाब लिखा जा रहा हो (एक लंबी range में
पढ़ी जा रही फ़िल्म), वह उसी पल कट जाता है।

## 3. मीडिया ढूँढना { #3-find-the-media-item }

लाइब्रेरी के कॉल `library.swagger.json` में हैं। player को जिनकी ज़रूरत होती है:

- `GET /api/v1/libraries`: लाइब्रेरियाँ (`libraries[].id`, वीडियो के लिए `type`
  `LIBRARY_TYPE_MOVIES` या `LIBRARY_TYPE_SHOWS`);
- `GET /api/v1/media?libraryId=...&type=MEDIA_ITEM_TYPE_MOVIE`: किसी लाइब्रेरी की
  फ़िल्में (`items[]`); सीरीज़ के लिए `type=MEDIA_ITEM_TYPE_SERIES`;
- `GET /api/v1/media?parentId=<सीरीज़ की id>`: उसके सीज़न
  (`MEDIA_ITEM_TYPE_SEASON`), और `parentId=<सीज़न की id>`: उसके एपिसोड
  (`MEDIA_ITEM_TYPE_EPISODE`)।

`type` और `parentId` के बिना सूची में हर तरह की चीज़ें मिली होती हैं। चलाने लायक चीज़
एक फ़िल्म या एपिसोड है; उसकी `id` वही मीडिया id है जिसे अगले चरण इस्तेमाल करते हैं।

`GET /api/v1/media/{id}` चीज़ को उसकी `streams` के साथ लौटाता है। जो क्लाइंट ऑडियो या
सबटाइटल ट्रैक चुनने देता है, वह उन्हें **उनकी अपनी तरह के भीतर** गिनता है, उसी क्रम
में जिसमें चीज़ उन्हें दिखाती है, 0 से: पहली ऑडियो stream ऑडियो ट्रैक 0 है, फ़ाइल में
उसका `index` कुछ भी हो। नीचे `audioTrack`, `subtitleTrack` और `/subtitle/{track}`
की गिनती यही है।

## 4. पूछना कि क्या भेजा जाएगा { #4-ask-what-will-be-served }

```http
GET /api/v1/media/{id}/playback-info?videoCodecs=h264,hevc&audioCodecs=aac,ac3,eac3&containers=mp4,mkv&maxAudioChannels=6&audioTrack=0
Authorization: Bearer <accessToken>
```

parameter डिवाइस के बारे में बताते हैं। कोई न हो तो वही माना जाता है जो एक आम ब्राउज़र
चलाता है, जो नेटिव ऐप के लिए शायद ही सही हो: इन्हें बताएँ।

| Parameter | मतलब |
| --- | --- |
| `videoCodecs` | वीडियो codec जिन्हें decoder लेता है: `h264`, `hevc`, `vp9`, `av1`। |
| `audioCodecs` | ऑडियो codec जिन्हें डिवाइस decode करता है: `aac`, `mp3`, `opus`, `flac`, `ac3`, `eac3`, `dts`, `truehd`। |
| `containers` | container जिन्हें player फ़ाइल के रूप में खोलता है। Matroska फ़ाइल जैसी है वैसी सिर्फ़ उस क्लाइंट को दी जाती है जो `mkv` बताता है। |
| `pixelFormats` | pixel format जिन्हें decoder लेते हैं (`yuv420p`, `yuv420p10`, `hevc:yuv420p10`)। |
| `hdr` | `1` जब स्क्रीन HDR10 या HLG दिखाती है; वरना HDR स्रोत को SDR में बदला जाता है। |
| `dv` | `1` जब स्क्रीन Dolby Vision भी दिखाती है और डिवाइस प्रोफ़ाइल 8 की स्ट्रीम चलाता है। सिर्फ़ `hdr` के साथ पढ़ा जाता है: दो लेयर वाला प्रोफ़ाइल 7 ट्रैक तब प्रोफ़ाइल 8.1 में बदलकर भेजा जाता है, सिर्फ़ उसकी HDR10 बेस लेयर की जगह। |
| `maxAudioChannels` | ऑडियो आउटपुट के चैनल (स्टीरियो टीवी के लिए 2)। |
| `maxHeight`, `maxWidth` | decoder की सीमा, या दर्शक की चुनी क्वालिटी। |
| `maxH264Level`, `maxH264Height` | H.264 decoder की सीमाएँ, जब वे बाक़ी से कम हों। |
| `maxBitrate` | क्लाइंट की खुद लगाई सीमा, kbit/s में। |
| `networkType` | `cellular` प्रोफ़ाइल की मोबाइल सीमा लागू करता है। |
| `fmp4AudioPassthrough` | `mp3` जब player fragmented MP4 के अंदर MP3 लेता है। |
| `audioTrack` | चलाने वाला ऑडियो ट्रैक। न हो तो: जिसे प्रोफ़ाइल की भाषाएँ चुनें। |
| `subtitleTrack` | चालू किया गया सबटाइटल ट्रैक। सिर्फ़ चित्र वाला सबटाइटल फ़ैसला बदलता है: उसे तस्वीर में स्थायी रूप से जोड़ दिया जाता है (burn-in)। |

जवाब:

```json
{
  "play_method": "direct_stream",
  "video_decision": "copy",
  "audio_decision": "copy",
  "subtitle_decision": "external",
  "transcode_reasons": ["container_incompatible"]
}
```

`play_method` चरण 6 का URL तय करता है: `direct_play` का मतलब है डिवाइस फ़ाइल को जैसी
है वैसी पढ़ता है, `/stream` खोलें; कोई और मान (`direct_stream`, `transcode`) का मतलब
है सर्वर stream बनाता है, HLS master खोलें।

तस्वीर और आवाज़ के साथ क्या होता है, यह `video_decision` और `audio_decision` में है:
`copy` (ट्रैक जैसा फ़ाइल में है वैसा भेजा जाता है, segment में दोबारा पैक करके) या
`transcode` (दोबारा encode; `video_codec`, `audio_codec`, `max_height`,
`max_audio_channels` बताते हैं किसमें)। `play_method: transcode` दो `copy` फ़ैसलों
के साथ भी आ सकता है: तब कारण फ़ाइल के बारे में होता है, ट्रैक के बारे में नहीं, जैसे
`sibling_audio_undecodable` (फ़ाइल का कोई दूसरा ऑडियो ट्रैक डिवाइस decode नहीं कर
सकता, इसलिए पूरी फ़ाइल नहीं दी जाती)। `transcode_reasons` चुनाव समझाता है, दिखाने या
log के लिए; नए कारण आ सकते हैं। फ़ैसला वही है जो master करता है: वही parameter भेजने
पर master वही देता है जो यह जवाब बताता है। सर्वर वहाँ कैसे पहुँचता है, यह
[प्लेबैक कैसे तय होता है](../playback/how-playback-is-decided.md) में समझाया गया है।

## 5. स्ट्रीम token बनवाना { #5-mint-a-stream-token }

player मीडिया के URL खुद लोड करता है, अक्सर header जोड़ने का तरीक़ा न होने पर। उसे
सेशन token की जगह स्ट्रीम token दें:

```http
POST /api/v1/media/{id}/stream-token?purpose=native
Authorization: Bearer <accessToken>
```

```json
{"token": "1dd3966e-...", "mediaId": "..."}
```

token इस मीडिया के प्लेबैक route खोलता है, इस प्रोफ़ाइल के लिए, और कुछ नहीं। उसकी अवधि हर इस्तेमाल पर आगे बढ़ती है: उससे किया हर अनुरोध उसे बढ़ा देता है। `purpose=native` उसे वह
लंबी उम्र देता है जो नेटिव player को लंबे विराम में टिके रहने के लिए चाहिए; इसके बिना
token दो अनुरोधों के बीच कुछ मिनट चलता है, जो लगातार लोड करने वाले player के लिए ठीक
है। URL में सेशन token (`?token=<JWT>`) प्लेबैक route पर मना है: URL में सिर्फ़
स्ट्रीम token जा सकता है।

स्ट्रीम token तीन तरह से काम करता है: URL में `?token=`,
`Authorization: Bearer <स्ट्रीम token>`, या `evey_hls` cookie जिसे सर्वर उस मीडिया के
HLS जवाबों पर लगाता है।

## 6. stream खोलना { #6-open-the-stream }

**सीधा प्लेबैक:**

```
GET /api/v1/media/{id}/stream?token=<स्ट्रीम token>
```

फ़ाइल जैसी डिस्क पर है, byte range के साथ (`Range: bytes=0-` पर 206)। इसे सिर्फ़
`direct_play` पर खोलें: किसी और तरीक़े पर डिवाइस यह फ़ाइल नहीं पढ़ सकता।

**HLS** (`direct_stream` और `transcode`), चरण 4 वाले क्षमता parameter के साथ:

```
GET /api/v1/media/{id}/hls/master.m3u8?token=<स्ट्रीम token>&videoCodecs=h264,hevc&audioCodecs=aac,ac3,eac3&containers=mp4,mkv&maxAudioChannels=6&audioTrack=0
```

यह URL player (AVPlayer, ExoPlayer/Media3, hls.js) को दें। master जिस भी चीज़ का
हवाला देता है (variant playlist, ऑडियो rendition, सबटाइटल rendition, segment, key),
वह एक relative URI है जिसमें सर्वर की ज़रूरत की हर चीज़ पहले से है, token समेत: उसे
master के URL के सापेक्ष हल करें और जैसी है वैसी माँगें, उसे कभी दोबारा न बनाएँ।
segment fragmented MP4 (CMAF) हैं। मीडिया का हर ऑडियो ट्रैक master की एक ऑडियो
rendition है (`EXT-X-MEDIA TYPE=AUDIO`, अपनी भाषा के साथ), हर टेक्स्ट सबटाइटल एक WebVTT
rendition (`TYPE=SUBTITLES`, `X-EVEY-TRACK` = उसका सबटाइटल ट्रैक नंबर): player नए
master के बिना इन्हें बदलता है। `audioTrack` सिर्फ़ डिफ़ॉल्ट वाला चुनता है।

**DASH:** यही route `master.m3u8` की जगह `manifest.mpd` के साथ उन्हीं segment पर एक
MPD लौटाता है। MPD के सबटाइटल URI में token नहीं होता: DASH player को manifest के जवाब
से लगी `evey_hls` cookie रखनी चाहिए, या स्ट्रीम token को `Authorization: Bearer` के
रूप में भेजना चाहिए।

master के वैकल्पिक parameter: `startSec` (प्लेबैक कहाँ से शुरू होगा, ताकि सर्वर वे
segment पहले तैयार करे; manifest फिर भी 0 से शुरू होता है और player आगे जाता है),
`screenHeight` (स्क्रीन से ऊँची कोई rendition नहीं), `audioOffsetMs` (दर्शक की माँगी
आवाज़ की देरी, धनात्मक = बाद में), एपिसोड पर `gapless=1` (एक master जो सर्वर के बस में
हो तो अगले एपिसोड जोड़ता है)। spec उन parameter की सूची देती है जिन्हें सर्वर अपने दिए
URI में लिखता है (`fp`, `vd`, `src`, ...): क्लाइंट इन्हें कभी नहीं लगाता।

**HLS के बाहर सबटाइटल।** सीधे प्लेबैक के लिए टेक्स्ट ट्रैक WebVTT में लें:

```
GET /api/v1/media/{id}/subtitle/{track}?token=<स्ट्रीम token>
```

`{track}` सबटाइटल ट्रैक नंबर है। चित्र वाला ट्रैक (PGS, VobSub, DVB)
`application/vnd.evey.pgs` में जवाब देता है, Evey के अपने container में decode की
गई तस्वीरें जिनका ढाँचा इस API का हिस्सा नहीं है; इसकी जगह क्लाइंट `playback-info`
और master को `subtitleTrack` भेजता है, और वह HLS stream चलाता है जिसमें सर्वर सबटाइटल को तस्वीर पर बना देता है।

**player के आसपास**, सब उसी token के साथ:

| Route | किसलिए |
| --- | --- |
| `GET /api/v1/media/{id}/segments` | इंट्रो, पिछली कहानी, आख़िरी क्रेडिट और झलक के हिस्से (`startMs`, `endMs`) छोड़ने वाले बटन के लिए; `introAutoSkip` बताता है कि सर्वर क्लाइंट से खुद छोड़ने को कहता है या नहीं। |
| `GET /api/v1/media/{id}/chapters` | अध्यायों के नाम और समय। |
| `GET /api/v1/media/{id}/trickplay` | seek bar के छोटे चित्र: एक WebVTT सूची जिसकी प्रविष्टियाँ sprite चित्रों के टुकड़ों की ओर इशारा करती हैं (`...#xywh=x,y,w,h`), URL लोड करने को तैयार। जब तक कोई न हो, ख़ाली। |
| `GET /api/v1/media/{id}/artwork/{artType}` | `poster`, `backdrop`, `logo`, `thumb`, `still`। सार्वजनिक, token के बिना। `?w=` चौड़ाई माँगता है (WebP, जब Accept header में उसका नाम हो)। |

## 7. सेशन खोलना, प्रगति बताना { #7-open-the-session-report-progress }

प्लेबैक सेशन वह है जिसे सर्वर "देख रहा है" गिनता है: वह आगे चलाने की स्थिति, देखने का
इतिहास, खाते की stream सीमाएँ और एडमिन का अभी चल रहे प्लेबैक वाला पैनल रखता है।

```http
POST /api/v1/playback/start
Authorization: Bearer <accessToken>
Content-Type: application/json

{"mediaItemId": "...", "deviceName": "Living room TV", "clientName": "My Player"}
```

जवाब सेशन है; उसकी `id` रखें। `deviceName` और `clientName` वह है जो एडमिन देखता है;
अनुरोध के `playMethod` और `deviceId` field आज सहेजे नहीं जाते। फिर चलाते समय, हर कुछ
सेकंड में और रोकने, फिर चलाने और आगे-पीछे जाने पर:

```http
POST /api/v1/playback/progress
Authorization: Bearer <accessToken>
Content-Type: application/json

{"sessionId": "ps-...", "positionMs": 754000, "isPaused": false}
```

0 से ऊपर की स्थिति वाली हर रिपोर्ट उसे कुछ सेकंड में सहेज देती है (सर्वर लिखने को
इकट्ठा करता है): `GET /api/v1/playback/{mediaItemId}/progress` उसे वापस पढ़ता है
(`positionMs`, `durationMs`, `percentComplete`, `played`)। अगला प्लेबैक उसी स्थिति से
`startSec` और आगे जाने के साथ शुरू करें। 5 मिनट से छोटी चीज़ आगे चलाने की स्थिति नहीं
रखती, और अवधि के 90% के बाद की स्थिति चीज़ को देखा हुआ चिह्नित करती है
(`played: true`)।

`GET /api/v1/playback/resume` "देखना जारी रखें" सूची है:
`{"items": [...], "progress": [...]}`, मीडिया और उनकी स्थितियाँ। कोई चीज़ इसमें तब
आती है जब उसकी सहेजी स्थिति 3 मिनट तक पहुँचती है, और देखी जाने पर निकल जाती है; 3 मिनट
से कम पर स्थिति उस चीज़ के लिए रखी जाती है, पर सूची उसे नहीं दिखाती।

जब खाता या प्रोफ़ाइल अपनी सीमा पर पहुँच जाए, `start` `RESOURCE_EXHAUSTED`
(HTTP 429) `errors.playback.max_streams_reached` या
`errors.playback.max_devices_reached` के साथ मना करता है। जो सेशन रिपोर्ट करना बंद कर
दे, उसे सर्वर कुछ समय बाद ख़त्म कर देता है: क्रैश हो चुका player stream की जगह नहीं घेरता।

## 8. रोकना { #8-stop }

आख़िरी स्थिति प्रगति रिपोर्ट के रूप में भेजें, फिर सेशन रोकें:

```http
POST /api/v1/playback/stop
Authorization: Bearer <accessToken>
Content-Type: application/json

{"sessionId": "ps-..."}
```

`stop` सेशन ख़त्म करता है; यह कोई स्थिति नहीं सहेजता। इसके अनुरोध का `positionMs`
field आज पढ़ा नहीं जाता: रखी गई स्थिति आख़िरी बताई गई स्थिति है।

## गड़बड़ियाँ { #errors }

| स्थिति | कब | क्या करें |
| --- | --- | --- |
| 401 | कोई पहचान नहीं, ख़त्म हुआ सेशन token, अनजाना या ख़त्म हुआ स्ट्रीम token, प्लेबैक URL में सेशन token। | सेशन refresh करें, या नया स्ट्रीम token बनवाएँ, और फिर कोशिश करें। |
| 403 `X-Evey-Error: profile_closed` | बच्चों की प्रोफ़ाइल अपने समय के बाहर। | `next_open` दिखाएँ; प्रोफ़ाइल चुनने या अभिभावक से खुलवाने का विकल्प दें। |
| 403 बाक़ी | किसी दूसरे मीडिया पर इस्तेमाल हुआ स्ट्रीम token, किसी दूसरे खाते की प्रोफ़ाइल। | इस मीडिया के लिए token बनवाएँ। |
| 404 | ऐसी कोई चीज़ नहीं, या जिसे यह प्रोफ़ाइल नहीं देख सकती (लाइब्रेरी की पहुँच नहीं, पैरेंटल कंट्रोल)। सर्वर जानबूझकर तीनों में एक जैसा जवाब देता है। | दोबारा कोशिश न करें। |
| 410 `X-Evey-Error: stale_rendition` | transcode की गई rendition (`stream_N.m3u8` और उसके segment) जिसका प्लेबैक master पढ़ने के बाद बदल गया: सर्वर पर कोई सेटिंग बदली, या URL के parameter अब उसी प्लेबैक को नहीं बताते। | `playback-info` और master दोबारा माँगें, और player को मौजूदा स्थिति पर दोबारा लोड करें। |
| 410 बिना `X-Evey-Error` | copy की गई rendition (`od_...`) की playlist या segment जिसकी फ़ाइल master पढ़ने के बाद डिस्क पर बदल दी गई (उसका `src` parameter अब डिस्क की फ़ाइल का नाम नहीं लेता)। | वही: HLS या DASH URL पर कोई भी 410 मतलब `playback-info` से दोबारा बनाना। |
| 503 `X-Evey-Error` के साथ | सर्वर अभी नहीं दे सकता। `too_many_streams`, `calibrating`, `file_not_ready`, `cache_full`: `Retry-After` सेकंड बाद फिर कोशिश करें। `file_needs_remux`, `source_too_heavy`: दोबारा कोशिश से कुछ नहीं बदलता (पहले में एडमिन को फ़ाइल remux करनी होगी, दूसरे में ऐसा डिवाइस चाहिए जो स्रोत जैसा है वैसा पढ़े)। | संदेश code के हिसाब से चुनें; body का `message` तकनीकी अंग्रेज़ी है। |
| 503 बिना `X-Evey-Error` | प्लेबैक अनुरोधों की दर सीमा। | `Retry-After` के बाद फिर कोशिश करें। |

प्लेबैक route पर गड़बड़ी की body JSON (`{"message": "..."}`) होती है जो
`Content-Type: text/plain` के साथ भेजी जाती है: type कुछ भी बताए, body पढ़ें, और
status व `X-Evey-Error` पर भरोसा करें। gateway route (साइन-इन, प्रोफ़ाइल, लाइब्रेरी,
प्लेबैक सेशन) गड़बड़ियाँ gRPC status के रूप में देते हैं,
`{"code": ..., "message": ..., "details": [...]}`, जिसमें `message` प्रोफ़ाइल की भाषा
में अनुवादित होता है।

## एक पूरा उदाहरण { #a-complete-example }

`curl` और `jq` के साथ एक shell सेशन, साइन-इन से रोकने तक। यह पहली लाइब्रेरी की पहली
फ़िल्म ऐसे डिवाइस पर चलाता है जो H.264 और AAC decode करता है और MP4 फ़ाइलें खोलता है।

```sh
SERVER=https://media.example.com

# 1. साइन-इन
LOGIN=$(curl -s -X POST "$SERVER/api/v1/auth/login" \
  -H 'Content-Type: application/json' -H 'X-Persistent-Session: true' \
  -d '{"username":"alice","password":"secret"}')
ACCESS=$(echo "$LOGIN" | jq -r .accessToken)
REFRESH=$(echo "$LOGIN" | jq -r .refreshToken)
USER_ID=$(echo "$LOGIN" | jq -r .user.id)
AUTH="Authorization: Bearer $ACCESS"

# 2. प्रोफ़ाइलें (डिफ़ॉल्ट पहले से चालू है)
curl -s "$SERVER/api/v1/users/$USER_ID/profiles" -H "$AUTH" | jq '.profiles[] | {id, name, isKids, hasPin}'

# 3. एक फ़िल्म
LIB=$(curl -s "$SERVER/api/v1/libraries" -H "$AUTH" | jq -r '.libraries[0].id')
MEDIA=$(curl -s "$SERVER/api/v1/media?libraryId=$LIB&type=MEDIA_ITEM_TYPE_MOVIE" -H "$AUTH" | jq -r '.items[0].id')

# 4. इस डिवाइस के लिए फ़ैसला
CAPS='videoCodecs=h264&audioCodecs=aac&containers=mp4&maxAudioChannels=2'
INFO=$(curl -s "$SERVER/api/v1/media/$MEDIA/playback-info?$CAPS" -H "$AUTH")
METHOD=$(echo "$INFO" | jq -r .play_method)

# 5. एक स्ट्रीम token
TOKEN=$(curl -s -X POST "$SERVER/api/v1/media/$MEDIA/stream-token?purpose=native" -H "$AUTH" | jq -r .token)

# 6. player को देने वाला URL
if [ "$METHOD" = direct_play ]; then
  URL="$SERVER/api/v1/media/$MEDIA/stream?token=$TOKEN"
else
  URL="$SERVER/api/v1/media/$MEDIA/hls/master.m3u8?token=$TOKEN&$CAPS"
fi
echo "$URL"

# 7. सेशन और प्रगति
SESSION=$(curl -s -X POST "$SERVER/api/v1/playback/start" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"mediaItemId\":\"$MEDIA\",\"deviceName\":\"Shell\",\"clientName\":\"example\"}" | jq -r .id)
curl -s -X POST "$SERVER/api/v1/playback/progress" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"sessionId\":\"$SESSION\",\"positionMs\":60000,\"isPaused\":false}"

# 8. आख़िरी स्थिति, फिर रोकना
curl -s -X POST "$SERVER/api/v1/playback/progress" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"sessionId\":\"$SESSION\",\"positionMs\":90000,\"isPaused\":true}"
curl -s -X POST "$SERVER/api/v1/playback/stop" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"sessionId\":\"$SESSION\"}"

# सर्वर ने स्थिति रखी (कुछ सेकंड में लिखी गई)
sleep 6
curl -s "$SERVER/api/v1/playback/$MEDIA/progress" -H "$AUTH" | jq '{positionMs, durationMs}'
```

## एक पूरे क्लाइंट का बाकी हिस्सा { #the-rest-of-a-complete-client }

ऊपर का क्रम एक टाइटल चलाता है। रोज़ इस्तेमाल होने वाला ऐप बिना कीबोर्ड के साइन
इन भी करता है, होम स्क्रीन भरता है, देखने की स्थिति रखता है, ऑफ़लाइन के लिए
डाउनलोड करता है, संगीत और फ़ोटो चलाता है, और खाते के दूसरे डिवाइसों से बात
करता है। gRPC परिभाषाओं से बने route [सार्वजनिक API](public/README.md) की
फ़ाइलों में बताए गए हैं; हाथ से लिखे route यहाँ बताए गए हैं, क्योंकि कोई
OpenAPI फ़ाइल उन्हें नहीं ढकती।

### बिना पासवर्ड के साइन इन { #signing-in-without-a-password }

**Quick Connect** किसी टीवी को पहले से साइन-इन डिवाइस से जोड़ता है:

1. टीवी `POST /api/v1/auth/quick-connect/initiate?secretAware=true` कॉल करता
   है (यह query पैरामीटर है, बॉडी नहीं; लंबे सेशन के लिए
   `X-Persistent-Session: true` जोड़ें)। जवाब में `code`, `secret` और
   `expiresAt` होते हैं, दो मिनट बाद का समय। टीवी `code` के आख़िरी छह अक्षर
   बड़े अक्षरों में दिखाता है।
2. साइन-इन डिवाइस पर उपयोगकर्ता उन्हें टाइप करता है:
   `POST /api/v1/auth/quick-connect/authorize` के साथ `{"code": "K7Q2MX"}`।
   बच्चों की प्रोफ़ाइल, या पैरेंटल कंट्रोल वाली प्रोफ़ाइल, मना की जाती है (403
   `errors.auth.profiles_need_non_kids`); अनजान या समाप्त कोड पर जवाब 404
   `errors.user.invalid_expired_code` है।
3. टीवी सीक्रेट को `X-Quick-Connect-Secret` हेडर (या `?secret=`) में भेजकर
   अपने टोकन लेता है: या तो वह `GET /api/v1/auth/quick-connect/{code}` पूछता
   रहता है, जो मंज़ूरी तक `{"authorized": false}` देता है, फिर एक बार
   `{"authorized": true, "auth": {"accessToken": "...", "refreshToken": "..."}}`;
   या वह इवेंट स्ट्रीम `GET /api/v1/auth/quick-connect/{code}/events` खोलता है,
   जो एक `data:` पंक्ति भेजती है: `{"event": "authorized", "accessToken": ...,
   "refreshToken": ...}`, `{"event": "expired"}` या `{"event": "error"}`।

नया सेशन खाते की डिफ़ॉल्ट प्रोफ़ाइल के लिए काम करता है। साइन आउट
`POST /api/v1/auth/logout` है, `{"refreshToken": "..."}` के साथ, जो उस डिवाइस
का सेशन ख़त्म करता है; `GET /api/v1/users/me` साइन-इन उपयोगकर्ता लौटाता है।

### होम स्क्रीन { #the-home-screen }

`GET /api/v1/feeds/config` उन पंक्तियों की सूची देता है जो प्रोफ़ाइल दिखाती है,
`feedType`, `enabled`, `displayOrder` और `maxItems` के साथ (एडमिनिस्ट्रेटर के
डिफ़ॉल्ट, प्रोफ़ाइल के चुनावों के साथ मिलाकर)। कई पंक्तियों का
`/api/v1/feeds/` के नीचे अपना route है (`recently-added`, `recommended`,
`similar/{mediaItemId}`, `resume-playback`, `next-episode`), जो
`{"items": [...]}` देता है; बाकी (`most_popular`, `collections`, `library:<id>`,
`plugin:<id>`) का वहाँ कोई route नहीं है। आधिकारिक ऐप की "देखना जारी रखें"
पंक्ति `GET /api/v1/playback/resume` है ([चरण 7](#7-open-the-session-report-progress)),
जिसमें चल रही सीरीज़ का अगला एपिसोड भी होता है; `GET /api/v1/playback/next-up`
हटा दिया गया है और खाली सूची देता है। किसी सीरीज़ का Play बटन
`GET /api/v1/playback/series/{seriesId}/play-target` पूछता है: आख़िरी चलाया गया
एपिसोड अगर अधूरा है, नहीं तो अगला, नहीं तो पहला।

### ब्राउज़ करना और देखने की स्थिति { #browsing-and-watch-state }

सब OpenAPI फ़ाइलों में है: खोज (`GET /api/v1/media/search`), फ़िल्टर
(`GET /api/v1/media/filter`, साथ में `/libraries/{id}/filter-facets` और
`/libraries/{id}/genres` किसी लाइब्रेरी के मानों के लिए), सीज़न सहित सीरीज़
(`GET /api/v1/media/{id}/series-aggregate`), लोग, कलेक्शन, पसंदीदा, अंगूठा ऊपर
और नीचे (`/media/{id}/rate`), प्लेलिस्ट और मीडिया अनुरोध। देखने की स्थिति:
`POST /api/v1/playback/{mediaItemId}/watched` और `/unwatched`, इतिहास
`GET /api/v1/playback/history` पर, और `DELETE /api/v1/playback/history`, जो
प्रोफ़ाइल की सारी प्रगति मिटा देता है। `GET /api/v1/playback-settings`
एडमिनिस्ट्रेटर के चुने स्किप बटनों की लंबाई देता है (`skipForwardSeconds`,
`skipBackwardSeconds`)।

### किसी प्रदाता से सबटाइटल { #subtitles-from-a-provider }

दर्शक सर्वर के सबटाइटल प्रदाता से सबटाइटल लाकर किसी टाइटल में जोड़ सकता है,
उसे देखने वाले सभी के लिए:

- `GET /api/v1/media/{id}/subtitles/search?language=fr`:
  `{"results": [{"fileId", "fileName", "language", "format", "rating"}]}`;
- `POST /api/v1/media/{id}/subtitles/download` के साथ
  `{"fileId": 123, "language": "fr", "format": "srt"}`: सहेजे गए सबटाइटल के
  साथ 201;
- `GET /api/v1/media/{id}/subtitles`: इस तरह जोड़े गए सबटाइटल।

किसी को हटाना (`DELETE /api/v1/media/{id}/subtitles/{subtitleId}`) सिर्फ़
एडमिनिस्ट्रेटर कर सकता है।

### ऑफ़लाइन डाउनलोड { #offline-downloads }

नीचे का हर route टाइटल का स्ट्रीम टोकन (चरण 5) लेता है और साथ देखने वाले
मेहमान का टोकन मना करता है।

- **फ़ाइल जैसी है:** `GET /api/v1/media/{id}/download?token=...`, बाइट रेंज के
  साथ।
- **ऐसी कॉपी जिसका ऑडियो डिवाइस चला सके** (वीडियो और सबटाइटल कॉपी, ऑडियो
  स्टीरियो AAC में फिर से एन्कोड):
  `POST /api/v1/media/{id}/compat-download?renderable=aac,mp3` इसे शुरू करता
  है और `{"status", "error", "permille"}` देता है। `status` होता है
  `unnecessary` (फ़ाइल में `renderable` में से कोई ऑडियो ट्रैक पहले से है),
  `preparing` (202), `ready`, `failed` या `absent`।
  `GET /api/v1/media/{id}/compat-download/status` पूछते रहें, फिर
  `GET /api/v1/media/{id}/compat-download` डाउनलोड करें (तैयार होने तक स्थिति
  के साथ 409)।
- **720p की हल्की कॉपी, टुकड़ों में:**
  `GET /api/v1/media/{id}/reduced-download/plan` बिना कुछ शुरू किए बताता है कि
  कॉपी फ़ायदेमंद है या नहीं (`available`), सर्वर इसकी सलाह देता है या नहीं
  (`offer`), उसका `estimatedBytes` और `sliceSec` सेकंड के `slices` की संख्या।
  `POST /api/v1/media/{id}/reduced-download` इसे शुरू करता है; स्थिति में
  `slicesReady`, `slices` और `durationMs` जुड़ते हैं, और `status`
  `interrupted` भी हो सकता है (फिर से शुरू करने के लिए दोबारा POST)।
  `GET .../reduced-download/slice/{n}` क्रम से लें: 409 का मतलब अभी बना नहीं,
  410 का मतलब पहले ही छोड़ा गया, और टुकड़ा n लेने से उससे पहले के टुकड़े छूट
  जाते हैं। टुकड़े Matroska फ़ाइलें हैं जिन्हें डिवाइस पर क्रम से जोड़ना होता
  है; जुड़ी फ़ाइल की अवधि `durationMs` पर सेट करनी होती है।
  `DELETE .../reduced-download` अंत में सर्वर को मुक्त करता है।

ये दोनों कॉपियाँ सिर्फ़ उस सर्वर पर होती हैं जो इन्हें बना सकता है; नहीं तो
route 404 देते हैं, जिसका मतलब है "पेश न करें"। कलेक्शन, प्लेलिस्ट, ट्रैक और
एल्बम अपने टोकन से डाउनलोड होते हैं: `POST /api/v1/download-token/{id}`
`{"token": "..."}` लौटाता है, सिर्फ़ उसी id के लिए मान्य, फिर
`GET /api/v1/collections/{id}/download?token=...` (या `/playlists/{id}/download`,
`/music/tracks/{id}/download`, `/music/albums/download?libraryId=...&albumId=...`,
`albumId` के लिए बना टोकन)।

### संगीत और फ़ोटो { #music-and-photos }

सूचियाँ `music.swagger.json` और `photo.swagger.json` में हैं। ट्रैक फ़ाइल की तरह
चलता है, बाइट रेंज के साथ: `GET /api/v1/music/tracks/{id}/stream`। क्योंकि
ऑडियो प्लेयर और इमेज व्यू अक्सर हेडर सेट नहीं कर पाते, कुछ route सेशन टोकन
`?token=` के रूप में स्वीकार करते हैं, सिर्फ़ GET में: ट्रैक की स्ट्रीम, ट्रैक
और एल्बम का कवर, `GET /api/v1/photos/{id}/serve` (चौड़ाई के लिए `?w=`,
`?fmt=webp`), प्रोफ़ाइल अवतार, टाइटल की आर्टवर्क और
`GET /api/v1/media/{id}/snapshot`। बाकी सभी route URL में सेशन टोकन मना करते
हैं।

`POST /api/v1/music/tracks/{id}/played` प्रोफ़ाइल के लिए एक प्ले गिनता है। ट्रैक
चलते समय लगभग हर दस सेकंड `POST /api/v1/music/nowplaying`, `{"sessionId",
"trackId", "deviceName", "positionMs", "isPaused"}` के साथ (और अंत में
`"stopped": true`), उसे एडमिनिस्ट्रेटर के Now Playing पैनल में दिखाता है;
जवाब का `remoteCommand` (`pause`, `stop`, ...) उसी पैनल से आया आदेश है।
`GET /api/v1/music/nowplaying/{sessionId}/command` एक आदेश के लिए 25 सेकंड तक
रुकता है।

### प्रोफ़ाइल { #profiles }

प्रोफ़ाइल `user.swagger.json` से बनाई, बदली और हटाई जाती हैं। अवतार
`multipart/form-data` के रूप में अपलोड होता है, फ़ील्ड `avatar`, अधिकतम 5 MB की
इमेज: `POST /api/v1/profiles/{profileId}/avatar`। प्रोफ़ाइल की पैरेंटल
सेटिंग्स `GET` और `PUT /api/v1/profiles/{id}/parental` पर हैं, उसके घंटे
`PUT /api/v1/profiles/{id}/schedule` पर।

### सूचनाएँ { #notifications }

ऐप में सूचनाओं की सूची, बिना पढ़ी सूचनाओं की गिनती और हर प्रोफ़ाइल की सेटिंग्स
`notification.swagger.json` में हैं। सर्वर इन्हें स्ट्रीम नहीं करता:
`GET /api/v1/notifications/unread-count` पूछते रहें। ऐप बंद होने पर सूचना पाने
के लिए डिवाइस को [वेब पुश](web-push.md) से सब्सक्राइब करें।

### साथ में देखना { #watch-together }

रूम `syncplay.swagger.json` से बनाया और जॉइन किया जाता है
(`POST /api/v1/syncplay/rooms`, रूम कोड के साथ `POST /api/v1/syncplay/join`)।
बिना खाते वाला व्यक्ति `POST /api/v1/syncplay/join-code` और `{"code": "..."}`
से जुड़ता है, जो `{"token", "roomId", "mediaId", "mediaType", "code"}` देता है:
`token` सिर्फ़ उसी टाइटल का स्ट्रीम टोकन है, सिर्फ़ वीडियो रूम के लिए (म्यूज़िक
रूम के लिए 409), जो डाउनलोड नहीं कर सकता।

प्लेबैक एक WebSocket से साथ रहता है, `/api/v1/syncplay/rooms/{roomId}/ws`।
टोकन `Authorization: Bearer` में जाता है, या जहाँ WebSocket हेडर सेट नहीं कर
सकता वहाँ सबप्रोटोकॉल `Bearer.<token>` के रूप में: रूम में जुड़े सदस्य का सेशन
टोकन, या मेहमान का टोकन। संदेश JSON होते हैं, अधिकतम 8 KiB।

- सर्वर पहले `{"type": "state", "playing", "positionMs"}` (लाइव स्थिति) भेजता
  है, फिर `member_joined`, `member_left`, `host_changed` और दूसरों के कमांड।
- `play`, `pause` और `seek` (`positionMs` के साथ) सिर्फ़ होस्ट से माने जाते
  हैं। कोई भी सदस्य अपनी स्थिति के साथ `resync` भेज सकता है, जो पूरे रूम को
  वहाँ ले जाकर चलाता है, या `catch_up`, जो सिर्फ़ पूछने वाले को `state` देता
  है। `next`, `prev` और `setIndex` (`trackIndex`) होस्ट की ओर से म्यूज़िक
  रूम की कतार बदलते हैं।
- नियमित रूप से `{"type": "ping"}` भेजें: पिंग करने वाला क्लाइंट 90 सेकंड की
  चुप्पी के बाद हटा दिया जाता है, कभी पिंग न करने वाला 5 मिनट बाद।

### डिवाइसों के बीच रिमोट कंट्रोल { #remote-control-between-devices }

खाते का हर ऐप `/api/v1/devices/ws` पर एक WebSocket रख सकता है (टोकन के वही
नियम), ताकि खाते के दूसरे डिवाइसों से कमांड पा सके। उसका पहला फ़्रेम, 10 सेकंड
के भीतर:

```json
{"type": "register", "deviceId": "a stable id per install", "name": "Living room TV", "deviceType": "tv"}
```

`deviceType` होता है `tv`, `mobile` या `web`; `"listenOnly": true` ऐसा डिवाइस
रजिस्टर करता है जो सेटिंग बदलाव सुनता है पर कभी लक्ष्य के रूप में पेश नहीं
होता। इसके बाद डिवाइस को `{"type": "loadAndPlay", "mediaId", "positionMs"}`,
`play`, `pause`, `seek` (`positionMs`) मिलते हैं, और `{"type":
"settingsChanged", "scope": "profile" | "homeLayout", "profileId"}` जब सर्वर
पर रखी कोई सेटिंग कहीं और बदली हो। सर्वर 120 सेकंड से चुप सॉकेट बंद कर देता
है; आधिकारिक ऐप लगभग हर 45 सेकंड `{"type": "ping"}` भेजते हैं। एक खाते में
अधिकतम 50 डिवाइस होते हैं।

किसी को चलाने के लिए: `GET /api/v1/devices` अभी जुड़े लक्ष्यों की सूची देता है
(`{"devices": [{"id", "name", "type", "connectedAt"}]}`), और
`POST /api/v1/devices/{id}/command` ऊपर के कमांड में से एक भेजता है (जब वह
डिवाइस अब जुड़ा न हो तो 404)।

ऐप जब तक सामने है, `POST /api/v1/presence/heartbeat` उपयोगकर्ता को
एडमिनिस्ट्रेटर के पैनल में ऑनलाइन दिखाता है।

## यह API अभी क्या नहीं करती { #what-this-api-does-not-cover-yet }

सर्वर के सिंगल साइन-ऑन (OpenID Connect) से साइन इन आधिकारिक ऐप के अपने पते
(`evey://oidc-callback`) पर लौटता है: तीसरे पक्ष का ऐप इसे पूरा नहीं कर सकता,
और पासवर्ड या Quick Connect से साइन इन करता है। `/api/v1/client-updates/` के
नीचे के ओवर-द-एयर अपडेट सिर्फ़ आधिकारिक ऐप के लिए हैं।

<!-- sources
login, refresh, profile switch, PIN proof: internal/app/user/auth.go - RefreshToken ; internal/adapters/driving/http/auth_handler.go - verifyPIN, writePINResult ; proto/evey/v1/user.proto - RefreshTokenRequest
persistent session: cmd/evey/gateway.go - gatewayHeaderMatcher ; internal/adapters/driving/grpcapi/user_handler.go - refreshTTLOverride ; internal/config/config.go - EVEY_JWT_ACCESS_TTL, EVEY_JWT_REFRESH_TTL, EVEY_JWT_REFRESH_LONG_TTL
opening hours: internal/adapters/driving/http/profile_closed.go - allowedWhileClosed, gateProfile, WriteProfileClosed ; internal/adapters/driving/http/schedule_handler.go ; internal/domain/user/schedule.go - OverrideUntil
track numbering: internal/adapters/driving/http/transcode_vod_fingerprint.go - explicitAudioTrack ; internal/app/transcoding/source_facts.go - SourceSubtitleCodec ; internal/adapters/driving/http/subtitle_handler.go
capabilities: internal/adapters/driving/http/client_capabilities.go - parseClientCapabilities ; internal/domain/transcoding/playback_decision.go - DefaultWebProfile ; internal/app/transcoding/decision.go - checkContainer
playback-info: internal/adapters/driving/http/transcode_handler.go - playbackInfoDTO ; docs/adr/0030-one-plan-one-decision.md
stream token: internal/adapters/driving/http/stream_token_handler.go ; internal/app/media/stream_token_store.go ; internal/adapters/driving/http/helpers.go - tokenRedactMiddlewareFn, jwtQueryRoutes
HLS dispatch, stale rendition: internal/adapters/driving/http/transcode_handler_vod.go - serveHTTP, refuseStaleFP
shed codes: internal/adapters/driving/http/transcode_vod_admission.go - writeShed ; internal/pkg/ratelimit/limiter.go - RefuseStreaming
session: internal/adapters/driving/grpcapi/playback_handler.go - StartStream, StopStream ; internal/app/playback/command_service.go - StopStream, EndStaleSessions, reportProgress, MinAutoResumeDurationMs ; internal/domain/playback/model.go - MinResumeRailPosition ; internal/adapters/driven/postgres/watch_progress_repo.go - GetResumeItems ; internal/app/playback/watch_progress_buffer.go
closed profile on the gateway: internal/adapters/driving/grpcapi/interceptors/profile_hours.go
quick connect: internal/adapters/driving/grpcapi/user_handler_quickconnect.go ; internal/adapters/driving/http/quickconnect_sse.go ; internal/adapters/driven/postgres/quick_connect_repo.go - GetByShortCode
home rails: internal/adapters/driving/grpcapi/feed_handler.go ; internal/adapters/driving/grpcapi/playback_handler.go - GetNextUp ; proto/evey/v1/playback.proto - GetSeriesPlayTarget
provider subtitles: internal/adapters/driving/http/subtitle_handler.go
offline: internal/adapters/driving/http/compat_download_handler.go ; internal/adapters/driving/http/reduced_download_handler.go ; internal/adapters/driving/http/download_token.go ; internal/pkg/reduceddl/reduceddl.go
session token in the URL: internal/adapters/driving/http/helpers.go - jwtQueryRoutes
music: internal/adapters/driving/http/music_handler.go ; avatar: internal/adapters/driving/http/avatar_handler.go
watch together: internal/adapters/driving/http/syncplay_handler.go - syncplayJoinByCodeHandler, extractWSToken ; internal/app/syncplay/hub.go - HandleCommand, ConnectMember
remote control: internal/adapters/driving/http/devices_handler.go ; internal/app/syncplay/device_registry.go ; internal/domain/syncplay/device.go ; frontend/packages/client/src/lib/deviceRegistrationCore.ts - PING_INTERVAL_MS
sso app flow: internal/adapters/driving/http/oidc_app_flow.go - oidcAppRedirect
play method vs track decisions: internal/app/transcoding/decision.go - applySiblingAudioUndecodable
410 on the packaged path: internal/adapters/driving/http/transcode_ondemand.go
spec conformance: internal/contractguard/streaming_spec_test.go
-->
