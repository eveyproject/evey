---
source_sha: 04cd7d2456c20c24af05a0fee7d01a8c706679b1c8ab975c90f2ec2b6844453e
reviewed: true
---
# क्लाइंट में प्लगइन इंटरफ़ेस दिखाना { #rendering-plugin-interfaces-in-a-client }

यह पेज उसके लिए है जो Evey सर्वर का क्लाइंट लिख रहा है (किसी और टूलकिट में
फ़ोन या टीवी ऐप, डेस्कटॉप क्लाइंट) और चाहता है कि प्लगइन उसमें दिखें। प्लगइन
वेब पेज साथ लाने के बजाय अपना इंटरफ़ेस डेटा के रूप में बता सकता है, नोड का एक
**दस्तावेज़**। क्लाइंट दस्तावेज़ को HTTP से लेता है और अपने विजेट से बनाता है:
न एम्बेडेड ब्राउज़र, न चलाने के लिए JavaScript।

आधिकारिक ऐप ठीक वही करते हैं जो यह पेज बताता है। उसी अनुबंध का जो हिस्सा
प्लगइन लिखने वाले को दिखता है वह [नेटिव इंटरफ़ेस](../plugins/native-ui.md) में
है, जहाँ हर नोड का संदर्भ भी है।

## कॉल { #the-calls }

सभी कॉल साइन इन किए हुए उपयोगकर्ता का सेशन टोकन लेते हैं,
`Authorization: Bearer <accessToken>`, जो
[प्लेबैक क्लाइंट लिखना](playback-client.md#1-sign-in) में बताए तरीक़े से मिलता
है। इन रूट पर API कुंजी स्वीकार नहीं होती।

### 1. सरफ़ेस ढूँढना { #1-find-the-surfaces }

```http
GET /api/v1/plugins
```

```json
{
  "plugins": [
    {
      "id": "0196f1d3-8a44-7f0e-b6a1-3c5d7e9f1b20",
      "name": "sdui-library-stats",
      "version": "1.0.0",
      "kind": "plugin",
      "webRoot": "",
      "frontend": [],
      "externalFetch": [],
      "hostPermissions": [],
      "sdui": [ { "slot": "home.section" }, { "slot": "library.sidebar" } ]
    }
  ]
}
```

सूची में चालू किए हुए प्लगइन होते हैं। `sdui` उन स्लॉट के नाम देता है जिन्हें
प्लगइन नेटिव सरफ़ेस से भरता है; यह हमेशा एक array होता है। `frontend` सैंडबॉक्स
वाले फ़्रेम के लिए वेब मॉड्यूल गिनाता है: बिना एम्बेडेड ब्राउज़र वाला क्लाइंट
उसे अनदेखा करता है।

स्लॉट ऐप में एक जगह है:

| स्लॉट | कहाँ बनाना है | भेजने का संदर्भ |
|---|---|---|
| `home.section` | होम स्क्रीन का एक हिस्सा | कोई नहीं |
| `home.hero` | होम स्क्रीन का ऊपरी भाग | कोई नहीं |
| `library.sidebar` | लाइब्रेरी की सामग्री के बग़ल में या नीचे | `libraryId` |
| `media.detail.sidebar` | फ़िल्म, सीरीज़ या एपिसोड के पेज पर | `mediaId` |
| `sidebar.bottom` | मुख्य नेविगेशन का निचला हिस्सा | कोई नहीं |

जिन स्लॉट के लिए आपके ऐप में जगह है उन्हें बनाएँ और बाक़ी छोड़ दें। जब ऐप
फ़ोरग्राउंड में लौटे तो सूची फिर लें: ऐप के चलते हुए प्लगइन इंस्टॉल, अपडेट और
बंद होते रहते हैं।

### 2. सरफ़ेस का दस्तावेज़ लेना { #2-fetch-a-surfaces-document }

```http
GET /api/v1/plugins/{id}/sdui/{slot}?surface=tv&version=1&mediaId={mediaId}
```

| क्वेरी | मान |
|---|---|
| `surface` | `web`, `mobile`, `tv` या `other` (डिफ़ॉल्ट)। प्लगइन को इशारे के तौर पर दिया जाता है। |
| `version` | स्कीमा का वह संस्करण जो क्लाइंट बनाता है: `1`। इसे भेजें। |
| `mediaId` | स्क्रीन पर मौजूद आइटम, `media.detail.sidebar` के लिए। |
| `libraryId` | स्क्रीन पर मौजूद लाइब्रेरी, `library.sidebar` के लिए। |

```json
{
  "version": 1,
  "layout": "grid",
  "refresh": 300,
  "nodes": [
    {
      "type": "panel",
      "title": "Library at a glance",
      "subtitle": "All libraries",
      "children": [
        { "type": "kv", "pairs": [ { "k": "Titles in all", "v": "100", "tone": "accent" } ] },
        { "type": "statBar", "items": [ { "label": "Films", "value": 30, "max": 100 } ] },
        { "type": "text", "value": "Counted when this panel was drawn.", "tone": "muted" }
      ]
    },
    {
      "type": "panel",
      "title": "Share of the titles",
      "subtitle": "",
      "children": [
        { "type": "table", "columns": ["Kind", "Titles", "%"], "rows": [ { "cells": ["Films", "30", "30 %"], "tone": "default", "to": "" } ] },
        { "type": "link", "label": "Search the library", "to": "/search", "tone": "accent" }
      ]
    }
  ]
}
```

सर्वर दस्तावेज़ को पहले ही जाँच चुका है: हर नोड का हर फ़ील्ड अपने टाइप के साथ
मौजूद है, डिफ़ॉल्ट भरे हुए हैं। बिना नोड वाले दस्तावेज़ का मतलब है कि प्लगइन के
पास दिखाने को कुछ नहीं: स्लॉट को कोई जगह न दें।

### 3. दबाया गया बटन भेजना { #3-send-a-pressed-button }

सिर्फ़ उस बटन के लिए जिसकी कार्रवाई `invoke` है:

```http
POST /api/v1/plugins/{id}/sdui/{slot}/actions?surface=tv&version=1&mediaId={mediaId}
Content-Type: application/json

{ "name": "verdict", "params": { "value": "like" } }
```

बटन की कार्रवाई का `name` और `params` बिना बदले भेजें, उसी क्वेरी के साथ जो
दस्तावेज़ लेते समय थी। जवाब सरफ़ेस का नया दस्तावेज़ है, उसी फ़ॉर्मेट में: उसे
पुराने की जगह बनाएँ। बॉडी 16 KiB तक सीमित है।

### स्टेटस { #statuses }

| स्टेटस | मतलब | क्या करें |
|---|---|---|
| `200` | दस्तावेज़। | उसे बनाएँ। |
| `400` | ग़लत बना अनुरोध। `{"message": "unsupported schema version", "supported": [1]}` के साथ: सर्वर भेजा गया `version` नहीं बोलता। | दोबारा कोशिश न करें। कुछ न बनाएँ। |
| `401` | सेशन टोकन नहीं है या उसकी अवधि ख़त्म हो गई। | टोकन रीफ़्रेश करें, एक बार फिर कोशिश करें। |
| `404` | ऐसा कोई सरफ़ेस नहीं: प्लगइन हट गया है, बंद है, रुका है, या अब वह स्लॉट नहीं भरता। | सरफ़ेस हटा दें; प्लगइन की सूची फिर लें। |
| `429` | बहुत ज़्यादा अनुरोध। | अगली बार लेने से पहले रुकें। |
| `502` | प्लगइन ने ऐसा दस्तावेज़ दिया जिसे सर्वर नहीं दे सकता। | "लोड नहीं हो सका" की एक छोटी पंक्ति दिखाएँ; बाद में फिर कोशिश करें। |
| `504` | प्लगइन ने पाँच सेकंड में जवाब नहीं दिया। | वही। |

जवाब कभी कैश नहीं किए जा सकते (`Cache-Control: no-store`): दस्तावेज़ देखने वाले
पर निर्भर करता है।

## दस्तावेज़ { #the-document }

```json
{ "version": 1, "layout": "stack", "refresh": 0, "nodes": [] }
```

| फ़ील्ड | मान |
|---|---|
| `version` | `1`। |
| `layout` | `stack` (एक नोड के नीचे दूसरा) या `grid` (जहाँ स्क्रीन चौड़ी हो वहाँ साथ-साथ; एक के नीचे एक रखना हमेशा सही रेंडरिंग है)। |
| `refresh` | जब तक सरफ़ेस दिख रहा है, अपने-आप होने वाले रीलोड के बीच के सेकंड, `0` यानी कोई नहीं, या `10` से `3600`। |
| `nodes` | बनाने के नोड, क्रम में। |

संस्करण 1 में सात नोड टाइप हैं। उनके फ़ील्ड
[नोड संदर्भ](../plugins/native-ui.md#nodes) में बताए गए हैं; सर्वर से जैसे
आते हैं, वे ये हैं:

| `type` | फ़ील्ड |
|---|---|
| `panel` | `title`, `subtitle`: टेक्स्ट। `children`: नोड। |
| `text` | `value`: टेक्स्ट। `tone`। |
| `kv` | `pairs`: `{k, v, tone}` की सूची। |
| `table` | `columns`: टेक्स्ट की सूची। `rows`: `{cells, tone, to}` की सूची। |
| `statBar` | `items`: `{label, value, max}` की सूची; संख्याएँ, `max` कम से कम 1। |
| `link` | `label`: टेक्स्ट। `to`: लक्ष्य। `tone`। |
| `button` | `label`: टेक्स्ट। `tone`। `action`: एक कार्रवाई या `null`। |

- **टेक्स्ट** ज़्यादा से ज़्यादा 500 कैरेक्टर का सादा टेक्स्ट है। उसे कभी
  मार्कअप की तरह न पढ़ें।
- **`tone`** `default`, `accent`, `ok`, `warn` या `muted` है। हर एक को अपनी
  थीम के एक रंग से जोड़ें। स्कीमा में कोई रंग नहीं आता।
- **लक्ष्य** (`to`) या तो ख़ाली है या ऐप का एक पथ: `/home`, `/search`,
  `/settings` और उनके नीचे का सब कुछ, `/library/{id}`, `/media/{id}`,
  `/player/{id}`। उसे उस चीज़ के लिए अपनी स्क्रीन से जोड़ें। वह कभी URL नहीं
  होता।
- **कार्रवाई** `{"type": "navigate", "to": "..."}`, `{"type": "refresh"}` या
  `{"type": "invoke", "name": "...", "params": {...}}` है, जहाँ `params`
  टेक्स्ट को टेक्स्ट से जोड़ता है।

## रेंडरिंग के नियम { #rendering-rules }

1. **नोड क्रम में बनाएँ**, अपने विजेट और अपनी थीम से। पैनल शीर्षक वाला एक
   समूह है; `statBar` का आइटम `value / max` तक भरी पट्टी है, जो ख़ाली और
   पूरी के बीच ही रहती है।
2. **कंट्रोल।** लक्ष्य वाला `link`, लक्ष्य वाली तालिका की पंक्ति और कार्रवाई
   वाला `button` कंट्रोल हैं: उन पर फ़ोकस आ सकता है, और वे टैप, क्लिक या
   रिमोट पर OK से चलते हैं। जिस `link` या पंक्ति का `to` ख़ाली है वह सादा
   टेक्स्ट है, और जिस `button` का `action` `null` है वह निष्क्रिय बनता है।
   टीवी पर हर कंट्रोल को फ़ोकस का एक पड़ाव बनाएँ, दस्तावेज़ के क्रम में, और
   बिना कंट्रोल वाले दस्तावेज़ को फ़ोकस का कोई पड़ाव न दें।
3. **नेविगेशन।** `link`, पंक्ति या `navigate` कार्रवाई पर लक्ष्य के लिए अपनी
   स्क्रीन खोलें। अगर आपके ऐप में उसके लिए कोई स्क्रीन नहीं है, तो कुछ न
   करें।
4. **`refresh` कार्रवाई।** दस्तावेज़ फिर लें।
5. **`invoke` कार्रवाई।** उसे भेजें, जवाब आने तक सरफ़ेस के बटन रोके रखें,
   और जवाब में आया दस्तावेज़ बनाएँ। ग़लती होने पर स्क्रीन पर मौजूद दस्तावेज़
   बनाए रखें।
6. **अपने-आप रीलोड।** जब तक सरफ़ेस दिख रहा है और `refresh` `0` नहीं है, हर
   `refresh` सेकंड पर फिर लें। जब वह स्क्रीन से हट जाए तो रुक जाएँ। अगला
   दस्तावेज़ लोड होते समय मौजूदा दस्तावेज़ स्क्रीन पर रखें, और अगर फ़ोकस वाला
   कंट्रोल अब भी मौजूद है तो फ़ोकस वहीं रखें।
7. **विफलता।** जो सरफ़ेस लोड नहीं होता वह एक छोटी पंक्ति लेता है, या कुछ
   नहीं; वह जिस स्क्रीन में है उसे कभी नहीं रोकता। हर 30 सेकंड से ज़्यादा
   बार फिर कोशिश न करें।

## अनजान टाइप, फ़ील्ड और संस्करण { #unknown-types-fields-and-versions }

स्कीमा बढ़ता है और इन नियमों को मानने वाला क्लाइंट नहीं टूटता। ये हर क्लाइंट के
लिए एक जैसे हैं, और सर्वर भी इन्हें लागू करता है, इसलिए क्लाइंट को आम तौर पर
ऐसा कुछ नहीं मिलता जिसे वह न जानता हो। फिर भी उसे इन्हें लागू करना होगा:
क्लाइंट उस सर्वर से पुराना हो सकता है जिससे वह बात करता है।

| क्लाइंट को क्या मिलता है | वह क्या करता है |
|---|---|
| ऐसा फ़ील्ड जिसे वह नहीं जानता | उसे अनदेखा करता है। |
| ऐसा `tone` या `layout` जिसे वह नहीं जानता | `default`, `stack` इस्तेमाल करता है। |
| कार्रवाई का ऐसा `type` जिसे वह नहीं जानता | बटन को निष्क्रिय बनाता है। |
| नोड का ऐसा `type` जिसे वह नहीं जानता, `fallback` फ़ील्ड के साथ | उसकी जगह `fallback` नोड बनाता है (जो ख़ुद अनजान हो सकता है और अपना फ़ॉलबैक रख सकता है)। |
| नोड का ऐसा `type` जिसे वह नहीं जानता, बिना `fallback` | नोड छोड़ देता है। उसके साथ वाले नोड बनते हैं। |
| ऐसा दस्तावेज़ जिसका `version` उसके बनाए जाने वाले संस्करणों में नहीं है | उस सरफ़ेस के लिए कुछ नहीं बनाता। |
| ऐसा `400` जो `supported` संस्करण गिनाता है | इस सर्वर पर, उस सरफ़ेस के लिए कुछ नहीं बनाता। |

सर्वर सिर्फ़ वही संस्करण देता है जो `version` में माँगा गया है। कई संस्करण
बोलने वाला नया सर्वर `version=1` माँगने वाले क्लाइंट को वही देता रहता है।

## अनुरूपता वेक्टर { #conformance-vectors }

[`conformance.json`](https://github.com/eveyproject/evey/blob/master/frontend/packages/client/src/sdui/conformance.json) में इस
पेज के नियम डेटा के रूप में हैं: `{name, input, output}` की एक सूची, जहाँ
`output` ठीक वही है जो `input` की जाँच से मिलना चाहिए। सर्वर और आधिकारिक ऐप
इसे अपने टेस्ट में दोहराते हैं, और यही उन्हें एक राय पर रखता है।

जो क्लाइंट दस्तावेज़ ख़ुद जाँचता है (यही सलाह है: इसी से पुराना क्लाइंट नए
सर्वर के सामने सुरक्षित रहता है) वह वही फ़ाइल दोहरा सकता है। जो क्लाइंट सर्वर
की जाँच पर भरोसा करता है वह हर `output` को रेंडरिंग के टेस्ट डेटा की तरह
इस्तेमाल कर सकता है: सब मिलकर उनमें हर नोड टाइप, हर कार्रवाई और हर डिफ़ॉल्ट
है।

दो संदर्भ प्लगइन असली दस्तावेज़ बनाते हैं जिनके सहारे डेवलप किया जा सकता है,
और दोनों मिलकर हर नोड टाइप इस्तेमाल करते हैं:
[`sdui-library-stats`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-library-stats/README.md) (सिर्फ़ पढ़ने
वाला) और [`sdui-watch-notes`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-watch-notes/README.md) (बटन,
एक फ़ॉलबैक)।

## एक पूरा उदाहरण { #a-complete-example }

```bash
SERVER=https://evey.example.com
AUTH="Authorization: Bearer $TOKEN"

# होम स्क्रीन के सरफ़ेस।
curl -s "$SERVER/api/v1/plugins" -H "$AUTH" \
  | jq -r '.plugins[] | select(any(.sdui[]; .slot == "home.section")) | .id'

# एक सरफ़ेस का दस्तावेज़, टीवी की तरह।
curl -s "$SERVER/api/v1/plugins/$PLUGIN/sdui/home.section?surface=tv&version=1" -H "$AUTH" | jq

# किसी शीर्षक के पेज पर दबाया गया बटन।
curl -s -X POST "$SERVER/api/v1/plugins/$PLUGIN/sdui/media.detail.sidebar/actions?surface=tv&version=1&mediaId=$MEDIA" \
  -H "$AUTH" -H "Content-Type: application/json" \
  -d '{"name": "verdict", "params": {"value": "like"}}' | jq
```

<!-- sources
routes, query, statuses: internal/adapters/driving/http/plugin_sdui_handler.go - registerPluginSduiRoutes, pluginSduiRequest, writePluginSdui ; internal/adapters/driving/http/plugin_sdui_handler_test.go
plugin list: internal/adapters/driving/http/plugin_public_handler.go - publicPlugin
service: internal/app/plugin/sdui_surface.go - Render, Invoke, ErrSduiNotFound, ErrSduiNoAnswer, ErrSduiBadAnswer
schema and rules: internal/domain/sdui/sdui.go - Sanitize, SupportedVersion ; frontend/packages/client/src/sdui/schema.ts ; frontend/packages/client/src/sdui/conformance.json
first-party client behaviour: frontend/packages/client/src/sdui/useSduiSurface.ts - useSduiSurface, SDUI_ERROR_RETRY_MS ; frontend/packages/client/src/native/SduiView.tsx
rate limit: cmd/evey/http.go - pluginSduiRL
-->
