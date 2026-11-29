---
source_sha: efd5d46b951be2ae0009cec0e597f3eea26b9bd18b83ab99eabe577c5c96ec0e
reviewed: true
---
# प्लगइन API संदर्भ { #plugin-api-reference }

वह अनुबंध जिसके हिसाब से प्लगइन लिखा जाता है: `plugin.yaml` के फ़ील्ड, वे दो gRPC
सर्विस जिनसे बैकएंड और सर्वर आपस में संवाद करते हैं, और `window.evey` bridge, जो
इंटरफ़ेस मॉड्यूल को उसके फ़्रेम में मिलता है। इनका इस्तेमाल करने वाला पूरा उदाहरण
[प्लगइन लिखना](dev-setup.md) में है; हर अनुमति क्या करने देती है और इंस्टॉलर क्या
मना करता है, यह [अनुमतियाँ और स्लॉट](security-model.md) में है।

## Manifest { #manifest }

हर ZIP के root फ़ोल्डर में एक `plugin.yaml` (या `plugin.yml`) होता है, ज़्यादा से ज़्यादा
1 MB का।

```yaml title="plugin.yaml"
name: my-plugin              # ज़रूरी; अनोखा, kebab-case
version: 1.2.3               # ज़रूरी; semver, X.Y.Z या X.Y.Z-label
kind: plugin                 # ज़रूरी; "plugin" या "theme"
language: nodejs             # प्लगइन के लिए ज़रूरी; कॉपी होने वाले stub चुनता है
entrypoint: node index.js    # प्लगइन के लिए ज़रूरी; वह कमांड लाइन जो सर्वर चलाता है

display_name: My Plugin      # वैकल्पिक; एक स्ट्रिंग, या एक map {en: ..., fr: ...}
description: "..."           # वैकल्पिक
author: "..."                # वैकल्पिक
min_evey_version: "1.0.0"    # वैकल्पिक; सर्वर के वर्शन से ऊपर हो तो इंस्टॉल/अपडेट मना

permissions:                 # बैकएंड और इंटरफ़ेस क्या कॉल कर सकते हैं
  - network
  - media.read
external_fetch:              # "network" के साथ ज़रूरी; सिर्फ़ होस्ट के नाम
  - api.themoviedb.org
capabilities:                # वे भूमिकाएँ जो प्लगइन निभाने का दावा करता है
  - metadata.provider

web_root: public/            # frontend बताया हो तो ज़रूरी; static फ़ाइलों के रूप में दिया जाता है
frontend:
  - slot: home.section       # अनुमति वाले स्लॉट में से एक
    src: public/front.js     # web_root के अंदर होना चाहिए

config_schema:               # प्लगइन के कार्ड पर कॉन्फ़िग पैनल के फ़ील्ड
  api_key:
    type: password           # किसी भी क्लाइंट को कभी वापस नहीं भेजा जाता
    label: API key           # दिखाया नहीं जाता: पैनल फ़ील्ड को उनकी key से नाम देता है
    required: true
  city:
    type: string
    default: Paris
    description: Resolved through geocoding
```

| फ़ील्ड | नियम |
|---|---|
| `name`, `version`, `kind` | ज़रूरी। `version` `X.Y.Z` या `X.Y.Z-label` जैसा होना चाहिए; अपडेट का वर्ज़न इंस्टॉल किए गए वर्ज़न से ऊँचा होना चाहिए। |
| `display_name` | वह नाम जो लोग देखते हैं; `name` वही पहचान रहता है जिससे अपडेट को उसके plugin से जोड़ा जाता है। एक अकेली स्ट्रिंग अंग्रेज़ी मानी जाती है और सभी भाषाओं के लिए चलती है; map की keys भाषा के कोड होते हैं (`en`, `fr`, `pt-BR`)। हर मान 1 से 40 अक्षरों का होता है, आगे-पीछे खाली जगह या control अक्षरों के बिना। अभी इसे थीम चुनने वाली जगह दिखाती है। |
| `language` | `kind: plugin` के लिए ज़रूरी, कोई भी मान। इससे तय होता है कि कौन से stub entrypoint के बगल में कॉपी हों (`sdk/<language>/` वाले)। shebang से शुरू होने वाली स्क्रिप्ट (`entrypoint: main.py`) के लिए `python`, `nodejs`, `php`, `ruby`, `lua`, `bash` और `sh` में इमेज में वह interpreter भी चाहिए। यह कुछ शुरू नहीं करता। |
| `entrypoint` | `kind: plugin` के लिए ज़रूरी। पहला शब्द पैकेज की कोई फ़ाइल है (binary, `native-binary` के साथ, या स्क्रिप्ट) या फिर इमेज की कोई कमांड जो उसके `PATH` में मिलती है (`node`, `python3`, `java`, `dotnet`), बाकी उसके arguments; कमांड न मिले तो इंस्टॉल मना हो जाता है। प्रोसेस प्लगइन के फ़ोल्डर में चलता है। |
| `permissions` | हर मान [अनुमतियों की सूची](security-model.md#permissions-catalog) में होना चाहिए। `network` के लिए `external_fetch` खाली नहीं होना चाहिए। `network.lan` किसी होस्ट का नाम नहीं लेता: एडमिन इंस्टॉल के बाद गंतव्य की अनुमति देता है ([LAN गंतव्य के नियम](security-model.md#lan-destination-rules))। |
| `external_fetch` | होस्ट के नाम। scheme और अंत का path पार्स के समय हटा दिए जाते हैं; होस्ट ठीक-ठीक मिलने चाहिए, `*.example.com` जैसा wildcard इंस्टॉल पर मना हो जाता है; बिना port वाली एंट्री सिर्फ़ port 80 और 443 की अनुमति देती है, `host:port` सिर्फ़ उसी port की; IP लिखने पर इंस्टॉल मना होता है ([नियम](security-model.md#external-fetch-rules))। |
| `capabilities` | `metadata.provider`, `media.read`, `media.write`, `webhook.receiver` या `notification.sender`; बाकी सब मना है। थीम कोई क्षमता नहीं बता सकती। |
| `web_root` | `frontend` खाली न हो तो ज़रूरी; relative, बिना `..`, बिना backslash। `.` प्लगइन का पूरा फ़ोल्डर देता है और सिर्फ़ एक चेतावनी लॉग करता है। |
| `frontend[]` | `slot` [स्लॉट की सूची](#slots) में होना चाहिए; `src` `web_root` के अंदर होना चाहिए। |
| `config_schema` | फ़ील्ड के नाम से `{type, label, description, required, default, min, max, options}` तक का map; `label` दिखाया नहीं जाता, पैनल फ़ील्ड को उनकी key से नाम देता है। टाइप: `string`, `text`, `password`, `boolean`, `integer`, `number`, `select` (`options: [{value, label}]` के साथ)। |

थीम (`kind: theme`) `language`, `entrypoint`, `permissions` या `capabilities` नहीं
बता सकती; उसका फ़ॉर्मैट [थीम](../themes.md) में है।

**Secret।** `type: password` वाला फ़ील्ड, या `secret: true` वाला फ़ील्ड, सामान्य
तरीके से सहेजा जाता है और बैकएंड को दिया जाता है, पर पढ़ने वाले हर route से छिपा
हुआ लौटता है, एडमिन का **कॉन्फ़िग** पैनल भी। पैनल को छिपे हुए मान को बिना बदले
सहेजने पर सहेजा हुआ मान बना रहता है, इसलिए किसी दूसरे फ़ील्ड को बदलने से secret
कभी नहीं मिटता। सर्वर इसे स्टोरेज में एन्क्रिप्ट करके रखता है और सिर्फ़ बैकएंड के लिए
डिक्रिप्ट करता है। जिस फ़ील्ड को प्लगइन का नया वर्ज़न secret बनाता है, उसे अपडेट
ख़ुद एन्क्रिप्ट करता है; सर्वर की मास्टर key के बिना वह अपडेट मना कर दिया जाता है।

## बैकएंड: दो सर्विस { #backend-the-two-services }

बैकएंड प्रोसेस और सर्वर दो Unix socket पर gRPC से संवाद करते हैं, जिनके रास्ते
environment में मिलते हैं:

```
EVEY_PLUGIN_ID=<plugin id>
EVEY_PLUGIN_SOCK=<path>   # आपका प्रोसेस यहाँ सुनता है और PluginService देता है
EVEY_HOST_SOCK=<path>     # आपका प्रोसेस HostService को कॉल करने के लिए यहाँ जुड़ता है
```

सर्वर अपने socket पर प्रोसेस को उस PID से पहचानता है जो kernel बताता है
(`SO_PEERCRED`); प्रोसेस को कोई token नहीं दिया जाता। हर प्लगइन के लिए कॉल 600
प्रति मिनट तक सीमित हैं। `proto/plugin/v1/plugin_api.proto` अनुबंध है; साथ आने
वाली भाषाओं के stub प्लगइन शुरू होने पर entrypoint के बगल में कॉपी हो जाते हैं
([पहले से क्या चाहिए](dev-setup.md#1-prerequisites))।

### टाइप और deprecated फ़ील्ड { #types-and-deprecated-fields }

प्लगइन API के नए फ़ील्ड सिर्फ़ वे प्रकार इस्तेमाल करते हैं जिन्हें हर भाषा एक
ही तरह पढ़ती है: `string`, `int32`, `double`, `bool`, messages, `repeated` और
`map<string, string>`। इनमें कोई `google.protobuf.Struct`, `Value`, `Any` या
`Timestamp` नहीं है, और कोई 64-बिट पूर्णांक नहीं। ID string होते हैं, तारीखें
UTC में RFC 3339 string, और मुक्त payload एक JSON object है जो ऐसे string
फ़ील्ड में रहता है जिसका नाम `_json` पर ख़त्म होता है।

इस नियम से पहले के छह फ़ील्ड deprecated हैं (proto में `[deprecated = true]`)।
वे काम करते रहते हैं, और हर एक का एक विकल्प है जिसे चुनना बेहतर है:

| Deprecated फ़ील्ड | विकल्प |
|---|---|
| `EventNotification.payload` (Struct) | `payload_json`, एक JSON object (खाली हो तो `{}`) |
| `EventNotification.timestamp` (Timestamp) | `occurred_at`, RFC 3339 |
| `EventResponse.result` (Struct) | event का typed जवाब (`metadata`, `history_users`, `history_export`), वरना `result_json` |
| `EmitEventRequest.payload` (Struct) | `payload_json` |
| `MediaItem.extra_fields` (Struct) | `extra_fields_json` |
| `MediaStream.bitrate` (int64) | `bitrate_bps` (int32, bits प्रति सेकंड) |

`WatchRecord` के तीन फ़ील्ड का प्रकार उसी जगह बदला, पुराना रूप नहीं रखा गया:
`last_played_at` एक RFC 3339 string है (पता न हो तो खाली), और `position_ms` व
`duration_ms` `int32` हैं।

**सर्वर क्या पढ़ता है।** जवाब में पहले वह typed फ़ील्ड आता है जो पूछे गए event
से मेल खाता है, फिर `result_json`, फिर deprecated `result`। `result_json` और
`payload_json` में एक JSON object होना चाहिए (आसपास की खाली जगह ठीक है; खाली
string को अनुपस्थित माना जाता है)। कुछ और हो तो उसे मना कर दिया जाता है, कभी
अनुमान नहीं लगाया जाता: जिस जवाब का `result_json` object नहीं है, वह अनुरोध
प्लगइन और फ़ील्ड का नाम बताने वाली error के साथ विफल होता है, और जिस
`EmitEvent` का `payload_json` object नहीं है, वह `INVALID_ARGUMENT` लौटाता है।
दोनों की सीमा 1 MiB है।

**सर्वर क्या भेजता है।** हमेशा दोनों रूप, हर प्लगइन को: event का Struct
`payload` और `timestamp` `payload_json` और `occurred_at` के साथ,
`MediaItem.extra_fields` `extra_fields_json` के साथ, और `MediaStream.bitrate`
`bitrate_bps` के साथ। प्लगइन फ़ील्ड-दर-फ़ील्ड बदल सकता है, और कोई प्लगइन कुछ
घोषित या तय नहीं करता।

**Deprecation की सूचना।** जब कोई प्लगइन deprecated फ़ील्ड
(`EventResponse.result` या `EmitEventRequest.payload`) भेजता है, सर्वर प्लगइन,
फ़ील्ड और उसके विकल्प के नाम के साथ एक चेतावनी दर्ज करता है, प्रति फ़ील्ड और
प्रति प्लगइन शुरुआत एक बार, और **Admin > Plugins** में प्लगइन के कार्ड पर, जब
तक वह प्लगइन चल रहा है, **पुराना API** बैज दिखता है। बैज वही दिखाता है जो चल
रहे प्लगइन ने सच में भेजा, घोषित संस्करण कभी नहीं: जो प्लगइन दोनों रूप पाता है
पर सिर्फ़ मौजूदा फ़ील्ड भेजता है, उस पर बैज नहीं होता। बिना kind वाला Struct
value (एक खाली `Value`, जिसे कुछ लाइब्रेरी null के लिए लिखती हैं) प्लगइन और
फ़ील्ड पथ के साथ चेतावनी के रूप में दर्ज होता है।

### PluginService: सर्वर क्या कॉल करता है { #pluginservice-what-the-server-calls }

| Method | कब |
|---|---|
| `Initialize(plugin_id, config, host_version)` | जब प्रोसेस अपने socket से जुड़ जाए, एक बार। `config` में `config_schema` के वे मान होते हैं जो एडमिन ने सेट किए। शुरू होने से मना करने के लिए `error` के साथ `success: false` लौटाएँ। |
| `HealthCheck()` | समय-समय पर, ताकि चलता हुआ प्रोसेस अटके हुए प्रोसेस से अलग पहचाना जा सके। जब तक आप जवाब दे सकते हैं, `healthy: true` लौटाएँ। |
| `Shutdown(reason)` | जब प्लगइन अक्षम, अपडेट या अनइंस्टॉल हो, या सर्वर रुके। जवाब देने के बाद जल्दी बंद हो जाएँ। |
| `OnEvent(event_type, payload_json, occurred_at, source)` | `metadata.request`, उस प्लगइन को जिसके पास `metadata.provider` क्षमता हो (नीचे [मेटाडेटा अनुरोध](#metadata-requests)); `history.users` और `history.export`, `history.import` अनुमति वाले प्लगइन को, जब एडमिन कोई आयात तैयार करता या चलाता है (नीचे [देखने के इतिहास का आयात](#watch-history-import))। किसी भी दूसरे event पर `handled: false` लौटाएँ। |
| `GetCapabilities()` | अनुबंध में परिभाषित; सर्वर आज इसे कॉल नहीं करता। |

### HostService: प्लगइन क्या कॉल कर सकता है { #hostservice-what-the-plugin-can-call }

जिस कॉल की अनुमति manifest में नहीं बताई गई, वह `PermissionDenied` के साथ मना हो
जाती है। *दिया नहीं जाता* वाले method `Unimplemented` लौटाते हैं; वे आगे के किसी
वर्ज़न के अनुबंध का हिस्सा हैं, और यहाँ इसलिए लिखे हैं ताकि किसी stub से आपको
गलतफ़हमी न हो।

| Method | अनुमति | टिप्पणी |
|---|---|---|
| `Log(level, message, fields)` | कोई नहीं | प्लगइन के लॉग में लिखा जाता है, जो उसके कार्ड पर **लॉग** में दिखता है। |
| `GetConfig(key)` / `SetConfig(key, value)` | कोई नहीं | प्लगइन का कॉन्फ़िगरेशन: **कॉन्फ़िग** पैनल के मान, और वे कुंजियाँ जो प्लगइन खुद लिखता है। ज़्यादा से ज़्यादा 256 कुंजियाँ, 256 बाइट की कुंजी, 16 KiB का मान। |
| `GetData`, `SetData`, `DeleteData`, `ListDataKeys` | कोई नहीं | नीचे वाला [डेटा स्टोर](#data-store)। |
| `EmitEvent(event_type, payload_json)` | कोई नहीं | सर्वर की event bus पर `plugin.event.<event_type>` के रूप में प्रकाशित होता है, जहाँ वेबहुक इसकी सदस्यता ले सकते हैं। `payload_json` एक JSON object है; कुछ और हो तो `INVALID_ARGUMENT` लौटता है। |
| `GetMediaItem(id)`, `ListMediaItems(library_id, type, parent_id, limit, offset)` | `api.library` या `media.read` | मीडिया का पूरा रिकॉर्ड, `file_path`, `provider_ids` और `genres` के साथ। |
| `Fetch(url, method, headers)` | `network` | सैंडबॉक्स से बाहर जाने का अकेला रास्ता: `http` या `https`, `GET` या `HEAD`, `external_fetch` का कोई होस्ट; पता निकालने के बाद और redirect में भी निजी पते मना हैं। body 8 MiB तक सीमित है (`truncated` यह बताता है) और पूरा request 20 सेकंड तक। सर्वर अपनी तरफ़ से कोई credential नहीं जोड़ता। |
| `FetchLan(path, method, headers)` | `network.lan` | एडमिन के नेटवर्क का वह एक सर्वर जिसकी अनुमति एडमिन ने इस प्लगइन को दी है। प्लगइन अपनी query के साथ एक path देता है (`/Users?limit=50`); सर्वर अनुमति से URL बनाता है और API कुंजी जोड़ता है, जिसे प्लगइन कभी नहीं देखता। `GET` या `HEAD`; 3xx जैसा है वैसा लौटाया जाता है, कभी फ़ॉलो नहीं किया जाता। `Fetch` जैसी ही सीमाएँ। बिना अनुमति के कॉल `FAILED_PRECONDITION` लौटाता है ([LAN गंतव्य के नियम](security-model.md#lan-destination-rules))। |
| `ImportWatchHistory(records)` | `history.import` | किसी दूसरे मीडिया सर्वर से पढ़े गए ज़्यादा से ज़्यादा 500 देखने के रिकॉर्ड सर्वर को देता है, सिर्फ़ तब जब एडमिन का शुरू किया कोई आयात इस प्लगइन के लिए चल रहा हो (नीचे [देखने के इतिहास का आयात](#watch-history-import))। |
| `GetMediaStreams(id)` | `api.library` या `media.read` | किसी मीडिया की वीडियो, ऑडियो और सबटाइटल स्ट्रीम, जैसी जाँची गई (attachments छोड़कर), `MediaStream` का हर फ़ील्ड भरा हुआ, `bitrate_bps` और पुराना `bitrate` दोनों भरे। पहुँच का नियम `GetMediaItem` जैसा ही; अज्ञात id पर `NOT_FOUND`। |
| `SearchMedia`, `GetChapters`, `GetSubtitles` | `api.library` या `media.read` | *दिया नहीं जाता।* |
| `UpdateMetadata(media_item_id, fields, provider_ids)` | `api.metadata` या `media.write`, और `metadata.provider` क्षमता | बिना पूछे किसी फ़िल्म या सीरीज़ के लिए आपका टेक्स्ट देता है, जैसे [मेटाडेटा जवाब](#metadata-requests) देता। `fields` में `locale` (ज़रूरी) और `title`, `overview`, `tagline` में से कोई भी होता है; टेक्स्ट उस भाषा के लिए आपके पहले दिए टेक्स्ट की जगह लेता है, और सिर्फ़ `locale` वाला `fields` उसे हटा देता है। `provider_ids` मना है: आइटम की पहचान TMDB करता है। एक प्लगइन जो सहेजता है उसकी सीमा है: हर आइटम पर 16 भाषाएँ, कुल 200 000 टेक्स्ट और 128 MiB। इससे ऊपर कॉल `RESOURCE_EXHAUSTED` लौटाता है; पहले दिया गया टेक्स्ट बदलना या हटाना फिर भी संभव रहता है। |
| `GetUserPreferences` | `api.user` | *दिया नहीं जाता।* |
| `SendNotification` | `notification.sender` | *दिया नहीं जाता।* |

### मेटाडेटा अनुरोध { #metadata-requests }

जब भी सर्वर TMDB से किसी फ़िल्म या सीरीज़ का मिलान या रीफ़्रेश करता है, वह हर
सक्षम `metadata.provider` प्लगइन को `event_type` `metadata.request` वाला
`OnEvent` भेजता है, एक के बाद एक प्लगइन को, और हर एक के लिए 15 सेकंड तक इंतज़ार
करता है। `payload_json` में होता है:

| फ़ील्ड | सामग्री |
|---|---|
| `media_item_id` | आइटम की ID, बाद में `UpdateMetadata` के लिए। |
| `type` | `movie` या `series`। |
| `title`, `original_title` | सर्वर की भाषा में TMDB का शीर्षक, और मूल शीर्षक। |
| `year` | पता न होने पर मौजूद नहीं होता। |
| `provider_ids` | `tmdb`, `imdb` और आइटम की दूसरी ज्ञात ID। |
| `language` | TMDB के टेक्स्ट की भाषा, जैसे `fr`। |
| `locales` | सर्वर जो भी भाषाएँ दिखाता है। |

`handled: true` के साथ `metadata` लौटाएँ, एक `MetadataResult` जिसके `texts` में
हर भाषा के लिए एक `MetadataText` हो:

```js
{ handled: true, metadata: { texts: [
  { locale: "fr", title: "...", overview: "...", tagline: "..." },
  { locale: "de", overview: "..." },
] } }
```

बिना `locale` वाला टेक्स्ट अनुरोध की `language` में माना जाता है। जो फ़ील्ड आप
नहीं देते, उसे खाली छोड़ें। typed फ़ील्ड के बिना प्लगइन वही बात `result_json` में
JSON object के रूप में भी लौटा सकता है: `{"locale": "fr", "title": "...",
"overview": "...", "tagline": "...", "translations": {"de": {"overview":
"..."}}}`। भाषा टैग सिर्फ़ भाषा तक छोटे किए जाते हैं (`fr-FR` को `fr` पढ़ा
जाता है), और 8 KiB से बड़ा फ़ील्ड अनदेखा किया जाता है। एक जवाब उस आइटम के लिए
आपके पहले दिए सब कुछ की जगह लेता है; `handled: false`, या बिना टेक्स्ट वाला
जवाब, बताता है कि आप आइटम को नहीं जानते और आपका दिया टेक्स्ट मिटा देता है। कोई error या
समय सीमा पार होने पर आपका पहले दिया टेक्स्ट बना रहता है।

एडमिन चुनता है कि आपका टेक्स्ट `title`, `overview` और `tagline` में से किनकी
जगह ले, और आपसे एक साथ पूरी लाइब्रेरी के बारे में पूछ सकता है
([मेटाडेटा प्लगइन](../plugins.md#metadata-plugins))। सीज़न और एपिसोड नहीं भेजे
जाते।

### देखने के इतिहास का आयात { #watch-history-import }

`history.import` अनुमति वाला प्लगइन पढ़ता है कि किसी दूसरे मीडिया सर्वर के
उपयोगकर्ताओं ने क्या देखा, और उसे Evey को देता है, जो मीडिया और प्रोफ़ाइल खुद
ढूँढता है। व्यवहार में वह उस सर्वर को
[`FetchLan`](security-model.md#lan-destination-rules) से पढ़ता है, इसलिए वह
`network.lan` भी बताता है। आयात एडमिन चलाता है: वह हर स्रोत उपयोगकर्ता का मिलान
किसी Evey उपयोगकर्ता और प्रोफ़ाइल से करता है, आयात को सिमुलेट करता है, देखता है
कि वह क्या बदलेगा, और फिर उसे लागू करता है
([देखने का इतिहास आयात करें](../plugins.md#import-watch-history-from-jellyfin-or-plex))।
प्लगइन सिर्फ़ सिमुलेशन में हिस्सा लेता है; लागू करना वही लिखता है जो सिमुलेशन ने
दिखाया, प्लगइन से दोबारा पूछे बिना।
प्लगइन को दो `OnEvent` मिलते हैं:

| Event | `payload_json` | जवाब (`handled: true`) |
|---|---|---|
| `history.users` | `{}` | `history_users`: `users`, `HistoryUser` (नीचे) की सूची, स्रोत सर्वर के उपयोगकर्ता, 60 सेकंड के अंदर। विफल होने पर `error`, एक वाक्य के साथ जिसे एडमिन पढ़ता है। |
| `history.export` | `{"source_user_id": "...", "source_user_name": "..."}` | मिलान किए गए हर स्रोत उपयोगकर्ता के लिए एक बार, एक के बाद एक भेजा जाता है; सर्वर हर जवाब के लिए 30 मिनट तक इंतज़ार करता है। स्रोत से उस उपयोगकर्ता का इतिहास पेज दर पेज पढ़ें, और हर batch के लिए `ImportWatchHistory` कॉल करें; फिर `history_export` लौटाएँ, `sent` में सौंपे गए रिकॉर्ड की संख्या के साथ, और export बीच में रुक जाए तो `error` के साथ। |

एक `HistoryUser` में वह सब होता है जो एडमिन को उपयोगकर्ता का मिलान करने के लिए चाहिए:

| फ़ील्ड | सामग्री |
|---|---|
| `id`, `name` | स्रोत सर्वर पर उपयोगकर्ता की id और नाम। |
| `avatar_base64` | उपयोगकर्ता की तस्वीर, base64 में, छोटी (सर्वर से लगभग 96 px माँगें)। सर्वर इसे तभी रखता है जब decode होने के बाद यह अधिकतम 32 KiB की हो और इसके bytes एक PNG, JPEG, GIF या WebP छवि हों; बाकी सब हटा दिया जाता है, और उपयोगकर्ता बिना तस्वीर के दिखता है। उपयोगकर्ता की तस्वीर न हो तो खाली। |
| `audio_language`, `subtitle_language` | उपयोगकर्ता की भाषा सेटिंग्स, जैसे स्रोत उन्हें रखता है (`fre`, `en`, `pt-BR`); सेट न हों तो खाली। सर्वर उन्हें उस दो अक्षर वाले ISO 639-1 कोड में बदलता है जो Evey रखता है (`fre` और `fra` से `fr`, `pt-BR` से `pt`), और ऐसा मान हटा देता है जो किसी भाषा का नाम नहीं है (`und`, Plex का `C.`)। |
| `subtitle_mode` | स्रोत का अपने सबटाइटल मोड के लिए अपना शब्द (`Always`, `OnlyForced`, या Plex की संख्या), एडमिन को जैसा है वैसा दिखाया जाता है, अधिकतम 32 अक्षर। |

सर्वर हर सिमुलेशन की शुरुआत में भी एक बार `history.users` पढ़ता है, उन
भाषाओं के लिए जो वह पूर्वावलोकन में दिखाता है; उस समय की विफलता बस उन्हें
छोड़ देती है।

`ImportWatchHistory` सिर्फ़ सिमुलेशन की शुरुआत और उसके अंत के बीच स्वीकार होता
है, यानी उतने समय जितना सर्वर `history.export` के जवाबों का इंतज़ार करता है। वह
कुछ नहीं लिखता: रिकॉर्ड सिमुलेशन का पूर्वावलोकन बनाते हैं। उस समय के बाहर वह
`FAILED_PRECONDITION` लौटाता है, और 500 से ज़्यादा रिकॉर्ड वाला batch
`INVALID_ARGUMENT`। उसका जवाब batch की गिनती देता है:

| फ़ील्ड | रिकॉर्ड |
|---|---|
| `imported` | किसी मीडिया से मिलाए गए: पूर्वावलोकन में, एडमिन के लागू करने पर लिखे जाते हैं। |
| `unmatched` | जिनका मीडिया लाइब्रेरी में नहीं है; एडमिन की रिपोर्ट में सूचीबद्ध। |
| `skipped_user` | ऐसे स्रोत उपयोगकर्ता के जिसका मिलान एडमिन ने नहीं किया; कुछ नहीं लिखा जाता। |
| `ignored` | जिनमें रखने लायक कुछ नहीं: चलाया नहीं गया और एक मिनट से कम देखा गया। |

स्रोत का कोई पेज विफल होने का मतलब लाइब्रेरी का अंत नहीं है: रुकें, और `error`
के साथ जवाब दें, न कि ऐसे जवाब दें जैसे सब कुछ भेज दिया गया हो।

#### WatchRecord { #watchrecord }

एक रिकॉर्ड वह है जो एक स्रोत उपयोगकर्ता ने एक फ़िल्म या एक एपिसोड के साथ किया।

| फ़ील्ड | सामग्री |
|---|---|
| `source_user_id` | स्रोत सर्वर पर उपयोगकर्ता की ID, जैसी `history.users` ने सूचीबद्ध की। |
| `kind` | `movie` या `episode`। |
| `ids` | आइटम की **अपनी** ID, कुंजियाँ `tmdb`, `imdb`, `tvdb`: फ़िल्म की, या एपिसोड की। एपिसोड के लिए यहाँ कभी शो की ID न डालें। |
| `show_ids` | सिर्फ़ एपिसोड: **शो** की ID, वही कुंजियाँ। |
| `title`, `original_title` | फ़िल्म का शीर्षक, या एपिसोड के लिए **शो** का शीर्षक, एपिसोड का कभी नहीं। |
| `year` | फ़िल्म का वर्ष, या शो का पहला वर्ष; पता न हो तो `0`। |
| `season`, `episode` | सिर्फ़ एपिसोड। सीज़न `0` विशेष एपिसोड हैं। |
| `episode_end` | सिर्फ़ एपिसोड: कई एपिसोड वाली फ़ाइल का आखिरी एपिसोड (`episode` 1, `episode_end` 2); वरना `0`। range 10 एपिसोड तक काट दी जाती है। |
| `played` | स्रोत इसे देखा गया मानता है। |
| `position_ms`, `duration_ms` | रिज़्यूम की स्थिति और अवधि, `int32` मिलीसेकंड (ज़्यादा से ज़्यादा लगभग 24 दिन); न हो या पता न हो तो `0`। |
| `play_count` | कितनी बार देखा गया। |
| `last_played_at` | आखिरी बार कब देखा गया, RFC 3339 (`2023-11-14T22:13:20Z`)। स्रोत न जानता हो तो इसे खाली छोड़ें: यहाँ कभी export का समय न डालें। |
| `source_item_id` | स्रोत पर आइटम की ID, रिपोर्ट के लिए। |
| `files` | आइटम की फ़ाइलें जैसी स्रोत उन्हें देखता है, हर संस्करण के लिए एक `SourceFile`: `path` (स्रोत पर absolute), `library_relative_path` (उसकी स्रोत लाइब्रेरी के root के सापेक्ष, `/` से अलग; पता न हो तो खाली) और `size_bytes` (एक `double`, 2^53 तक सटीक; पता न हो तो `0`)। |

जो ID स्रोत के पास असल में नहीं है (`0`, `none`, खाली string), उसे छोड़ दें, और
IMDb ID उसके `tt...` रूप में लिखें।

सर्वर किसी रिकॉर्ड के साथ क्या करता है:

- **मीडिया ढूँढना।** पहले फ़ाइल: ऐसा `library_relative_path` जो किसी Evey फ़ाइल
  के उसकी लाइब्रेरी root के सापेक्ष path के बराबर हो (पहले बिल्कुल वैसा, फिर
  अक्षरों के case को अनदेखा करके जब सिर्फ़ एक फ़ाइल मेल खाए), वरना वही फ़ाइल नाम
  उसी आकार के साथ। इस तरह मिली फ़ाइल आइटम तय करती है, तब भी जब रिकॉर्ड की ID कहीं
  और इशारा करें; preview ऐसी अलग ID को जानकारी के लिए गिनता है, और फ़ाइल से मिले
  एपिसोड को सीज़न या नंबर की ज़रूरत नहीं होती। फ़ाइल न मिले तो फ़िल्म उसकी ID से
  ढूँढी जाती है, फिर उसके शीर्षक (या मूल शीर्षक) और वर्ष से; बिना वर्ष वाली
  फ़िल्म सिर्फ़ उसकी ID से ढूँढी जाती है। एपिसोड उसके शो के ज़रिए ढूँढा जाता है
  (`show_ids` से, फिर शो के शीर्षक और वर्ष से), फिर उसके सीज़न और नंबर से, और
  आखिर में उसकी अपनी `ids` से। मिले हुए मीडिया की हर कॉपी लिखी जाती है, हर
  लाइब्रेरी में। आयात Evey के मेटाडेटा या पहचान को कभी नहीं बदलता।
- **जो मायने रखता है उसे रखना।** जो रिकॉर्ड चलाया नहीं गया और एक मिनट से कम
  देखा गया, वह अनदेखा किया जाता है। ज्ञात अवधि के 90% या उससे आगे की स्थिति
  देखी गई मानी जाती है। देखा गया रिकॉर्ड आइटम को देखा गया चिह्नित करता है, कम से
  कम एक की प्ले गिनती के साथ, और अपनी स्थिति सिर्फ़ तब रखता है जब वह पहले मिनट
  से आगे हो (दोबारा देखना जो जारी है)।
- **कभी पीछे नहीं जाना।** रिकॉर्ड देखी गई चीज़ को कभी अचिह्नित नहीं करता, प्ले
  की गिनती कभी कम नहीं करता, और किसी ज़्यादा हाल की तारीख को कभी नहीं बदलता: एक
  ही आयात दो बार चलाने से दूसरी बार कुछ नहीं बदलता। बिना `last_played_at` वाला
  रिकॉर्ड Evey के पास पहले से मौजूद तारीख को कभी नहीं बदलता।
- **Evey की अपनी स्थिति के सामने।** हर प्रोफ़ाइल और मीडिया के लिए, देखा हुआ
  देखा हुआ ही रहता है अगर दोनों में से कोई एक पक्ष ऐसा कहे; फिर से शुरू करने की
  स्थिति आयात की तभी होती है जब उसकी तारीख Evey की तारीख से सख्ती से नई हो, वरना
  Evey की रहती है; प्ले गिनती दोनों में से बड़ी होती है, और Evey की गिनती से एक
  ज़्यादा जब आयात ही आइटम को देखा हुआ चिह्नित करता है; आखिरी बार चलाने की तारीख
  बाद वाली होती है। जिस मीडिया का नतीजा Evey की मौजूदा स्थिति ही हो, वह नहीं
  लिखा जाता।
- **ठीक वही जो दिखाया गया।** लागू करना पूर्वावलोकन के मान लिखता है, और पूरे आयात
  को मना कर देता है (`FAILED_PRECONDITION`) जब पूर्वावलोकन एक घंटे से पुराना हो,
  जब उसमें शामिल किसी उपयोगकर्ता का मिलान बदल गया हो, या जब उसके दायरे की कोई
  देखने की स्थिति उसकी गणना के बाद Evey में बदल गई हो।

### डेटा स्टोर { #data-store }

हर प्लगइन के पास एक स्थायी key/value स्टोर होता है, बिना कोई अनुमति बताए: cursor,
cache, आखिरी sync का समय, कुछ भी जो restart के बाद भी याद रखना हो। मान ऐसी
string हैं जिन्हें सर्वर नहीं पढ़ता; JSON खुद encode करें। प्लगइन की id पहचाने गए socket से आती है, इसलिए
प्लगइन सिर्फ़ अपने हिस्से में पढ़ता और लिखता है, और पूरा स्टोर प्लगइन के साथ
मिटा दिया जाता है।

| Method | काम |
|---|---|
| `SetData(key, value)` | मान बनाना या बदलना। |
| `GetData(key)` | `value` और `found` लौटाता है। |
| `DeleteData(key)` | कुंजी हटाना। |
| `ListDataKeys()` | प्लगइन की कुंजियाँ। |

**यहाँ कभी कोई secret न रखें।** डेटा स्टोर डेटाबेस में बिना एन्क्रिप्शन के रखा
जाता है। API key, पासवर्ड या token को `config_schema` के ऐसे फ़ील्ड में रखें जो
secret चिह्नित हो (`type: password`, या `secret: true`): सर्वर उन्हें स्टोरेज
में एन्क्रिप्ट करता है।

यह स्टोर पूरे प्लगइन के लिए एक है। **हर उपयोगकर्ता का** डेटा (विजेट देखने वाले
व्यक्ति की कोई पसंद) इंटरफ़ेस की तरफ़ रहता है, नीचे दी गई `prefs` अनुमति के ज़रिए।

## Frontend API { #frontend-api }

इंटरफ़ेस मॉड्यूल एक opaque origin वाले फ़्रेम में चलता है, `default-src 'none'` नीति
के साथ: होस्ट पेज, उसकी कुकी या उसके स्टोरेज तक कोई पहुँच नहीं, कोई फ़ॉर्म नहीं,
कोई popup नहीं, और `connect-src` सिर्फ़ `https` पर `external_fetch` के होस्ट तक
सीमित। बाकी सब `window.evey` से होकर जाता है, जो मॉड्यूल चलने से पहले डाला जाता
है। वही मॉड्यूल बिना बदले वेब ऐप में और मोबाइल और टीवी ऐप में चलता है।

### `evey.onInit(callback)` { #eveyoninitcallback }

होस्ट जो context भेजता है, उसके साथ एक बार कॉल होता है; context आने के बाद
रजिस्टर किया गया callback तुरंत कॉल होता है।

```js
evey.onInit(function (data) {
  // data.config          - प्लगइन के कॉन्फ़िगरेशन मान (config_schema)
  // data.context         - होस्ट का संदर्भ
  // data.locale          - चालू भाषा, जैसे "en-US"
  // data.theme           - "dark" या "light"
  // data.surface         - "web", "mobile" या "tv"
  // data.suggestedHeight - सिर्फ़ home.section: होस्ट की सुझाई ऊँचाई (px)
  // data.viewportHeight  - सिर्फ़ tv: पैनल की ऊँचाई, dp में
});
```

### `evey.navigate(path)` { #eveynavigatepath }

होस्ट ऐप्लिकेशन को `path` पर ले जाता है। सिर्फ़ `/home`, `/library`, `/media`,
`/player`, `/settings` और `/search` से शुरू होने वाले रास्ते माने जाते हैं; बाकी
सब (एडमिन वाला हिस्सा, साइन-इन, पूरा URL) चुपचाप छोड़ दिया जाता है।

### `evey.openExternal(url)` { #eveyopenexternalurl }

किसी सार्वजनिक कैटलॉग पेज को ब्राउज़र के नए टैब में खोलता है: `themoviedb.org` या
`imdb.com` का कोई `https` पता, इसके अलावा कुछ नहीं (कोई और पता चुपचाप छोड़ दिया
जाता है)। टैब सिर्फ़ प्लगइन के फ़्रेम में क्लिक के बाद खुलता है, इसलिए कोई प्लगइन
अपने आप पेज नहीं खोल सकता। सिर्फ़ वेब पर: फ़ोन और TV ऐप इसे अनदेखा करते हैं।
पुराने Evey में यह कॉल नहीं है; लिंक दिखाने से पहले
`typeof evey.openExternal === "function"` जाँच लें।

### `evey.toast(level, message)` { #eveytoastlevel-message }

होस्ट इंटरफ़ेस में एक toast दिखाता है। `level` `"success"`, `"error"` या `"info"`
है; `message` सादा टेक्स्ट है, 200 अक्षरों पर काटा जाता है; एक सेकंड में ज़्यादा
से ज़्यादा 3 toast दिखते हैं।

### `evey.resize(height)` { #eveyresizeheight }

स्लॉट को `height` पिक्सेल ऊँचा करने को कहता है, 50 और 800 के बीच रखा जाता है।
`0` स्लॉट को समेट देता है: जिस विजेट के पास दिखाने को कुछ नहीं, वह जगह नहीं
लेता। `home.section` विजेट बिना कुछ किए `data.suggestedHeight` पर खुलता है: होस्ट
जानता है कि उसने आपको किस जगह रखा है और वहाँ होम विजेट की जो ऊँचाई होती है वही
सुझाता है, ताकि हर विजेट एक ही आकार में दिखे। आकार तभी बदलें जब आपके पास इससे
बेहतर जानकारी हो।

### `evey.prefs.*` (अनुमति `prefs`) { #eveyprefs-permission-prefs }

मौजूदा उपयोगकर्ता की पसंद, प्लगइन के अपने हिस्से में, उस token के ज़रिए (यह प्लगइन, यह
उपयोगकर्ता) से जुड़ी हुई जो होस्ट फ़्रेम के लिए रखता है। हर कॉल एक promise
लौटाती है; अनुमति न हो तो वह reject होता है। पसंद डेटा स्टोर की तरह बिना
एन्क्रिप्शन के रखी जाती है: इनमें कभी कोई secret न रखें।

```js
await evey.prefs.set("units", "celsius");
const { value, found } = await evey.prefs.get("units");
const all = await evey.prefs.list();        // [{ key, value }]
await evey.prefs.delete("units");
```

### `evey.media.*` (अनुमति `public`) { #eveymedia-permission-public }

मीडिया आइटम की एक सुरक्षित झलक: id, टाइटल, टाइप, साल, सारांश, पोस्टर का URL।
साथ में फ़िल्म या सीरीज़ की सार्वजनिक कैटलॉग id (`tmdbId`, अज्ञात हो तो `0`, और
`imdbId`, अज्ञात हो तो खाली), ताकि प्लगइन उसके TMDB या IMDb पेज का लिंक दे सके।
कभी stream नहीं, और फ़ाइल का रास्ता या आकार भी नहीं, जब तक प्लगइन के पास
`media.files` भी न हो (नीचे देखें)।

```js
const item  = await evey.media.get(id);
const page  = await evey.media.list({ libraryId });  // { items, total }
const data  = await evey.media.poster(id);  // पोस्टर, data: URL के रूप में
```

`list` ज़्यादा से ज़्यादा 500 आइटम का एक पेज लौटाता है, सारे टाइप मिले-जुले
(सीरीज़, सीज़न, एपिसोड...), जब तक `type` उसे सीमित न करे। जिस प्लगइन को पूरी
लाइब्रेरी चाहिए, वह एक टाइप माँगता है और पेज दर पेज तब तक चलता है जब तक उसके पास
`total` आइटम न हो जाएँ:

```js
const page = await evey.media.list({ type: "MEDIA_ITEM_TYPE_MOVIE", page: 2, pageSize: 500 });
```

`media.files` अनुमति के साथ, और सिर्फ़ तब जब देखने वाला एडमिन हो, हर आइटम में
`filePath`, `fileSize` (एक स्ट्रिंग, API के हर 64-बिट नंबर की तरह) और `quality` भी
होते हैं: `width`, `height`, `videoCodec`, `hdrType` (SDR में खाली), `bitDepth`,
`bitrate` (बिट प्रति सेकंड), `durationMs`, `container`, `audioCodec` और
`audioChannels`, पहले वीडियो ट्रैक और डिफ़ॉल्ट ऑडियो ट्रैक से।
बाकी सबके लिए टोकन इस अनुमति के बिना बनता है और ये फ़ील्ड खाली रहते हैं: जो
मॉड्यूल सबको दिखता है वह इन पर भरोसा न करे, इनकी जगह `admin.nav` स्लॉट है।

`poster` एक `data:` URL लौटाता है, क्योंकि फ़्रेम की नीति सर्वर से सीधे तस्वीर
लोड करने से मना करती है; इसे `<img>` के स्रोत या texture की तरह इस्तेमाल करें।

### `evey.media.gaps()` (अनुमति `media.gaps`) { #eveymediagaps-permission-mediagaps }

लाइब्रेरी में क्या कम है, Evey का निकाला हुआ: मौजूद सीरीज़ के पहले से प्रसारित
एपिसोड जो नहीं हैं, और शुरू की गई सीरीज़-फ़िल्मों (saga) की रिलीज़ हो चुकी फ़िल्में
जो नहीं हैं। कोई सीरीज़ या saga क्या रखती है, यह Evey ख़ुद TMDB से अपनी रफ़्तार
से जानता है (सहेजा जवाब एक हफ़्ते बाद नया होता है); प्लगइन कभी TMDB को कॉल नहीं
करता, वह नतीजा पढ़ता है।

```js
const { series, sagas } = await evey.media.gaps();
// series: [{ seriesId, title, year, tmdbId, imdbId, fromCatalog, seasons: [{ season,
//   whole, episodes: [{ episode, title, airDate }] }] }]
// sagas: [{ collectionId, name, tmdbId, owned,
//   missing: [{ title, releaseDate, posterUrl, tmdbId }] }]
```

सिर्फ़ जो आ चुका है वही गिना जाता है: बिना तारीख़ का या आज के बाद की तारीख़ वाला
एपिसोड या फ़िल्म अभी कम नहीं है, और स्पेशल (सीज़न 0) अलग रखे जाते हैं। जिस
सीरीज़ को TMDB नहीं जानता, वह अपनी ही नंबरिंग के छेदों से दिखती है
(`fromCatalog` false): सबसे ऊँचे मौजूद एपिसोड से नीचे के कम एपिसोड, सबसे ऊँचे
मौजूद सीज़न से नीचे के कम सीज़न (`whole`, बिना एपिसोड सूची)। सिर्फ़ एडमिन के
सेशन पर, `media.files` की तरह।

`tmdbId` (सीरीज़, सागा, हर कम फ़िल्म) और `imdbId` (सीरीज़) सार्वजनिक कैटलॉग id हैं,
अज्ञात हों तो `0` या खाली, ताकि कोई निष्कर्ष अपने TMDB या IMDb पेज से जोड़ा जा सके।

### `evey.media.trash(ids)` (अनुमति `media.trash`, सिर्फ़ स्लॉट `admin.nav`) { #eveymediatrashids }

Evey से मीडिया फ़ाइलों को उनकी लाइब्रेरी के ट्रैश में ले जाने को कहता है। प्लगइन
सिर्फ़ माँगता है: Evey अपनी ही पुष्टि दिखाता है, हर आइटम के अपने रिकॉर्ड से
(टाइटल, साल, रास्ता, आकार, क्वालिटी), प्लगइन के भेजे से कभी नहीं, और जब तक एडमिन
वहाँ हाँ न कहे, कुछ नहीं हिलता।

```js
const res = await evey.media.trash([id1, id2]);
// { trashed: [{ id, trashedPath, pending }], failed: [{ id, message }] }
```

हाँ कहने पर हर फ़ाइल, अपने सबटाइटल और `.nfo` के साथ, अपनी लाइब्रेरी की जड़ में
`.evey-trash` में उसी relative रास्ते के नीचे चली जाती है, और आइटम Evey से हट जाता
है। डिस्क से कुछ नहीं मिटता: एडमिन वह फ़ोल्डर खाली करता है, और वापस रखी गई फ़ाइल
अगले स्कैन में लौट आती है। सिर्फ़ फ़िल्म या एपिसोड: सीरीज़ एक फ़ोल्डर है। एडमिन के
ना कहने पर promise `cancelled` के साथ reject होता है, और ब्राउज़र में `media.trash`
वाले प्लगइन के `admin.nav` पेज के अलावा कहीं भी `method not permitted` के साथ (फ़ोन
और TV ऐप अभी यह नहीं देते)। किसी एक फ़ाइल का इनकार (रीड-ओनली माउंट, फ़ाइल पहले
ही गायब) `failed` में लौटता है। `pending` तब true होता है जब फ़ाइल बैकग्राउंड में किसी
दूसरे डिस्क के ट्रैश फ़ोल्डर में कॉपी हो रही हो: कॉपी पूरी होने तक आइटम
`evey.media.list` में रहता है, और एडमिन को हर हाल में सूचना मिलती है।

`evey.media.restore(paths)` इसे उसी नियम के तहत पलटता है: `trashedPath` मानों से Evey
हर फ़ाइल और उसके सबटाइटल को उनकी जगह वापस रखता है और लाइब्रेरी स्कैन करता है, ताकि
टाइटल लौट आए, एक नई एंट्री के रूप में जो नाम से दोबारा पहचानी जाती है (पुरानी एंट्री
की प्लेबैक स्थिति वापस नहीं आती)। नतीजा `{ restored: [{ trashedPath, restoredPath }],
failed: [...] }` है; Evey लाइब्रेरी ट्रैश के बाहर का कोई भी रास्ता, और दोबारा भर चुकी
जगह मना करता है। कोई पुष्टि नहीं: यह कुछ नष्ट नहीं करता।

### `evey.assets.read(path)` { #eveyassetsreadpath }

प्लगइन की अपनी `web_root` की कोई फ़ाइल, relative रास्ते से, `data:` URL के रूप
में पढ़ता है: जो फ़ाइल बैकएंड ने चलते समय लिखी, वह cross-origin की चिंता के बिना
फ़्रेम में इस्तेमाल हो सकती है। सिर्फ़ प्लगइन की अपनी फ़ाइलें पहुँच में हैं।

### `evey.config.save(values)` (सिर्फ़ स्लॉट `admin.plugin.config` में) { #eveyconfigsavevalues }

प्लगइन का सर्वर config लिखता है, यानी वे मान जो कोई एडमिन `config_schema` के
हिसाब से तय करता है। दी गई कुंजियाँ सहेजे गए config में मिला दी जाती हैं, बाकी
कुंजियाँ जैसी हैं वैसी रहती हैं, और सर्वर नतीजे को schema के विरुद्ध ठीक वैसे ही
जाँचता है जैसे बने-बनाए फ़ॉर्म को। मान स्ट्रिंग होते हैं, जैसे फ़ॉर्म में। promise
`{ values }` के साथ पूरा होता है, यानी सहेजा गया config (गोपनीय फ़ील्ड छिपे हुए),
और किसी मान के अस्वीकार होने पर सर्वर के संदेश के साथ reject होता है।
`admin.plugin.config` के अलावा कहीं भी यह कॉल reject हो जाती है।

```js
await evey.config.save({ city: "Brest", lat: "48.39", lon: "-4.49" });
```

मौजूदा मान `onInit` में `config` के रूप में आते हैं, हर स्लॉट की तरह।

### टीवी पर { #on-a-television }

टीवी ऐप मॉड्यूल को एक WebView में चलाता है, और कुछ बातें जो ब्राउज़र में सच हैं,
वहाँ सच नहीं रहतीं:

- **अपने viewport से आकार तय न करें।** WebView के अंदर `window.innerHeight` वह
  स्लॉट है जो होस्ट ने अभी आपको दिया। आकार `data.viewportHeight` या
  `data.suggestedHeight` से तय करें।
- **न focus, न pointer।** विजेट को कभी D-pad का focus नहीं मिलता और hover नहीं
  होता; जो भी interactive है, वह वेब और मोबाइल के लिए है।
- **टेक्स्ट किनारों से दूर रखें।** टीवी overscan करते हैं: हर तरफ़ चौड़ाई और
  ऊँचाई का लगभग 5% खाली छोड़ें।
- **WebGL असली डिवाइस पर परखें।** shader डिवाइस के GPU और driver पर चलता है,
  आपके कंप्यूटर पर नहीं; noise के coordinates सीमित रखें।
  [eveyproject/evey-plugin-weather](https://github.com/eveyproject/evey-plugin-weather) ऊपर की सभी बातों के लिए नमूने वाला विजेट है।

## स्लॉट { #slots }

| स्लॉट | कहाँ दिखता है |
|---|---|
| `home.section` | होम पेज पर कंटेंट का एक सेक्शन |
| `home.hero` | होम पेज का सबसे ऊपर वाला बड़ा बैनर |
| `library.sidebar` | लाइब्रेरी वाले पेजों में साइड पैनल |
| `media.detail.sidebar` | मीडिया के जानकारी वाले पेज पर साइड पैनल |
| `player.overlay` | वीडियो प्लेयर के ऊपर एक परत |
| `settings.user.appearance` | उपयोगकर्ता सेटिंग्स का रूप-रंग वाला हिस्सा |
| `sidebar.bottom` | मुख्य नेविगेशन साइडबार का निचला हिस्सा |
| `admin.nav` | एडमिन मेन्यू में एक एंट्री, जो प्लगइन का अपना पेज खोलती है |
| `admin.plugin.config` | प्लगइन का अपना config पैनल, एडमिन की प्लगइन स्क्रीन पर उसके कार्ड में |

एडमिन वाले हिस्से में सिर्फ़ `admin.nav` और `admin.plugin.config` स्लॉट हैं। दोनों में
से कोई भी मौजूदा एडमिन स्क्रीन में कुछ नहीं डालता: `admin.nav` एक मेन्यू एंट्री जोड़ता
है जो प्लगइन का पेज उसी सैंडबॉक्स वाले फ़्रेम में खोलती है, एक ऐसे route पर जो सिर्फ़
एडमिन के लिए है; `admin.plugin.config` `config_schema` से बने फ़ॉर्म की जगह लेता है,
प्लगइन के अपने कार्ड के अंदर, ऐसे मान के लिए जिसे साधारण फ़ील्ड ठीक से नहीं चुन
पाता (जैसे एक ही नाम के शहरों में से कोई एक)। इनमें से किसी को भी माँगना मंज़ूरी
वाले फ़र्क में दिखता है। बाकी हर `admin.*`, `login.*`, `setup.*` और
`profile.security.*` स्लॉट इंस्टॉल के समय मना होता है।

## क्षमताएँ { #capabilities }

क्षमता वह भूमिका बताती है जो प्लगइन निभाने का दावा करता है: `metadata.provider`,
`media.read`, `media.write`, `webhook.receiver` या `notification.sender`। इंस्टॉलर
नाम जाँचता है, एडमिन पूर्वावलोकन में सूची देखता है और अपडेट पर हर नई क्षमता
देखता है, और सुरक्षा डैशबोर्ड उसे दर्ज करता है। सर्वर इनमें से एक के आधार पर
भेजता है: `metadata.provider` को [मेटाडेटा अनुरोध](#metadata-requests) मिलते हैं
और वह `UpdateMetadata` कॉल कर सकता है। बाकी आज कुछ नहीं भेजतीं;
`webhook.receiver` को कोई आने वाला request नहीं मिलता। प्लगइन असल में क्या कर
सकता है, यह उसकी **अनुमतियाँ** तय करती हैं।

## इंटरफ़ेस की अनुमतियाँ { #permissions-of-the-interface }

`public` और `prefs` बाकी अनुमतियों की तरह `permissions` में बताई जाती हैं। ये
बैकएंड प्रोसेस को कुछ नहीं देतीं; ये फ़्रेम में `evey.media.*` और `evey.prefs.*`
खोलती हैं। फ़्रेम के पास कभी token नहीं होता: होस्ट (प्लगइन, उपयोगकर्ता) तक
सीमित पाँच मिनट का एक token बनाता है और कॉल आगे भेजता है, और सर्वर डिफ़ॉल्ट रूप
से हर वह method मना करता है जिसका नाम token के दायरे में नहीं है
([ADR-0012](https://github.com/eveyproject/evey/blob/master/docs/adr/0012-plugin-token-deny-by-default.md))।

!!! note "प्लगइन कभी क्या नहीं माँग सकता"
    `admin.*`, `auth.*`, `system.*`, `user.write` और `library.write` पूरी तरह बंद
    हैं: इनका नाम लेने वाला manifest मना होता है, कोई token इन्हें कभी नहीं ले
    जा सकता, और एडमिन method प्लगइन token को मना करते हैं, उसका दायरा कुछ भी हो।

## उदाहरण { #examples }

`examples/plugins/` में मौजूदा manifest फ़ॉर्मैट वाले चलते प्लगइन हैं: Node.js
और Python में शुरुआती प्लगइन (`nodejs-example`, `python-example`), एक मेटाडेटा
provider (`metadata-example`), एक वेबहुक receiver (`webhook-receiver`), `public`
और `prefs` अनुमतियों और `admin.nav` स्लॉट के साथ डेटा स्टोर (`data-demo`) और
`config_schema` के हर फ़ील्ड टाइप का उदाहरण, `admin.nav` पेज के साथ
(`config-demo`)। `make plugin-zips` इन सबको पैक करता है। प्रोजेक्ट के अपने प्लगइन
और थीम - मौसम विजेट, CShell, Dark Blue और बाकी - हर एक [eveyproject](https://github.com/eveyproject) के तहत अपनी
अलग repository में रहते हैं।

<!-- sources
manifest fields, validation: internal/domain/plugin/model.go - PluginManifest, Validate, validateWebRoot, validateSrcUnderWebRoot, IsSecretConfigField ; internal/adapters/driven/pluginrunner/manifest.go - Parse, validateManifest, validateExternalFetch ; capabilities.go - KnownCapabilities, KnownPermissions
runtimes: internal/adapters/driven/pluginrunner/runtime_availability.go - CheckEntrypoint ; launchers: runner_start.go - resolveCommand ; launcher_resolve.go - lookupLauncher
config field types: frontend/apps/web/src/features/admin/PluginCard.tsx ; examples/plugins/config-demo/plugin.yaml
secrets masked: internal/adapters/driving/grpcapi/admin_plugin.go (SecretMask)
env vars, Initialize call: internal/adapters/driven/pluginrunner/runner_start.go ; ipc_client.go - Initialize, Shutdown, HealthCheck, OnEvent ; runner_control.go - SendEvent (no caller)
api version: internal/adapters/driving/pluginhost/compat/compat.go - Notification, Answer, EmitPayload, MediaItem, MediaStream ; json.go - DecodeObject, MaxBytes ; proto/plugin/v1/plugin_api.proto - EventNotification, EventResponse, MetadataResult, HistoryUsersResult, HistoryExportResult ; internal/domain/plugin/api_usage.go ; internal/adapters/driving/grpcapi/admin_plugin.go (deprecated_api) ; frontend/apps/web/src/features/admin/PluginCard.tsx (Deprecated API badge)
import matching: internal/app/historyimport
peer auth, rate limit: internal/adapters/driving/pluginhost/host_server.go - makePluginAuthInterceptor, pluginRPCRatePerMin ; peer_creds.go
host RPCs and permissions: internal/adapters/driving/grpcapi/plugin_interceptor.go ; fetch_lan.go - FetchLan ; import.go - ImportWatchHistory ; pluginhost/host_server.go - Log, GetConfig, SetConfig (maxConfigKeys, maxConfigKeyLen, maxConfigValueLen), EmitEvent (pluginEmittedEvent.EventName), GetMediaItem, GetMediaStreams, ListMediaItems, mediaItemToProto, UpdateMetadata (maxPluginTextField, normalizePluginLocale, library.CheckPluginTextQuota: MaxPluginTextLocalesPerItem, MaxPluginTextRows, MaxPluginTextBytes), GetUserPreferences (Unimplemented), UnimplementedHostServiceServer ; fetch.go - Fetch, maxFetchBytes, fetchTimeout
proto: proto/plugin/v1/plugin_api.proto - PluginService, HostService, InitRequest, FetchRequest, FetchResponse, MediaItem
frame policy: internal/adapters/driving/http/plugin_frame_handler.go - pluginFramePolicy ; frontend/packages/client/src/plugins/hostProtocol.ts - buildConnectSrc, ALLOWED_NAV_PREFIXES, SLOT_MAX_HEIGHT, clampSlotHeight, TOAST_MAX, TOAST_WINDOW_MS, TOAST_MAX_LENGTH ; frontend/packages/client/src/web/PluginIframe.tsx - MIN_SLOT_HEIGHT, suggestedSlotHeight ; frontend/packages/client/src/native/PluginWebView.tsx (surface)
bridge: frontend/packages/client/src/plugins/bridgeScript.ts - EveyBridge ; pluginRpc.ts - pluginRequestFor
slots: internal/domain/plugin/slots.go - AllowedSlots
token, deny by default: internal/app/plugin/token_service.go - PluginTokenTTL ; internal/pkg/auth/plugin_jwt.go - AllowedPluginScopes, forbiddenPrefix ; docs/adr/0003-plugin-scoped-tokens.md ; docs/adr/0012-plugin-token-deny-by-default.md
examples: examples/plugins/* ; Makefile - plugin-zips
-->
