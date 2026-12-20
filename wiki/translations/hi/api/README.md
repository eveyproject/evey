---
source_sha: 457d3ed5509f6fcb6982616f657bc0a9b1efc33483d2e9123b67796e78104317
reviewed: true
---
# सर्वर API { #server-api }

सर्वर की HTTP API, OpenAPI (Swagger 2.0) फ़ाइलों में बताई गई, हर सर्विस की एक फ़ाइल।
यह सूची बताती है कि किस फ़ोल्डर में क्या है और कॉल की पहचान कैसे होती है; असली
रेफ़रेंस फ़ाइलें खुद हैं।

| हिस्सा | क्या है |
|---------|-------------|
| [प्लेबैक क्लाइंट लिखना](playback-client.md) | एक प्लेबैक के कॉल, क्रम से, उस ऐप के लिए जो सर्वर से मीडिया चलाता है। |
| [वेब पुश](web-push.md) | किसी ब्राउज़र या नेटिव ऐप को एक प्रोफ़ाइल की सूचनाओं के लिए सब्सक्राइब करना, सर्वर क्या भेजता है, और वह रिले जिसकी नेटिव ऐप को ज़रूरत होती है। |
| [प्लगइन इंटरफ़ेस दिखाना](native-ui-client.md) | कॉल और रेंडरिंग के नियम, उस ऐप के लिए जो वे इंटरफ़ेस बनाता है जिन्हें प्लगइन डेटा के रूप में बताते हैं। |
| [सार्वजनिक API](public/README.md) | साइन-इन किया हुआ उपयोगकर्ता क्या कर सकता है: ब्राउज़ करना, चलाना, सहेजना, अनुरोध करना। |
| [एडमिन API](admin/README.md) | सर्वर का प्रशासन: कॉन्फ़िगरेशन, ट्रांसकोडिंग, बैकअप, मेटाडेटा, उपयोगकर्ता। |
| [प्लगइन API](plugins/README.md) | प्लगइन संभालना, वेबहुक, और वह पसंद जो प्लगइन का इंटरफ़ेस हर उपयोगकर्ता के लिए रखता है। |

हर `.swagger.json` फ़ाइल किसी भी OpenAPI टूल (Swagger UI, Postman, Insomnia) में
import हो जाती है। HTTP route `proto/evey/v1/` की gRPC परिभाषाओं से बनाए जाते हैं,
इसलिए फ़ाइल में किसी method का नाम उसके पीछे वाला gRPC method है। एक फ़ाइल अपवाद है:
`public/streaming.swagger.json` उन route को बताती है जिन्हें player सीधे लोड करता है
(फ़ाइल, HLS और DASH, सबटाइटल, चित्र), जो gRPC method नहीं हैं। यह हाथ से लिखी गई है,
और जैसे ही यह कोड के route और parameter से मेल नहीं खाती, एक test फ़ेल हो जाता है
([ADR-0032](https://github.com/eveyproject/evey/blob/master/docs/adr/0032-streaming-routes-are-public-api.md))।

## पहचान { #authentication }

API तक चार तरह की पहचान पहुँचती है, सब `Authorization` header में स्वीकार होती हैं:

| पहचान | कौन | कैसे |
|---|---|---|
| सेशन token | किसी ऐप से साइन-इन किया हुआ व्यक्ति | `Bearer <token>`, साइन-इन करने पर मिलता है और ऐप इसे नया करता रहता है। |
| API कुंजी | एक script, उस एडमिन की ओर से जिसने इसे बनाया | `Bearer evey_...` (`Bearer` लगाना वैकल्पिक है)। दायरे वाली, रद्द की जा सकने वाली: [वेबहुक और API कुंजियाँ](../webhooks-api-keys.md)। |
| स्ट्रीम token | एक player, एक ही मीडिया के लिए | `POST /api/v1/media/{id}/stream-token` से बनता है, और सिर्फ़ उसी मीडिया के प्लेबैक route इसे स्वीकार करते हैं। जो player header नहीं भेज सकता वह इसे URL में रखता है (`?token=`); प्लेबैक URL में सेशन token मना किया जाता है। |
| प्लगइन token | प्लगइन का इंटरफ़ेस, होस्ट पेज के ज़रिए | एक प्लगइन और एक उपयोगकर्ता के लिए पाँच मिनट को बनाया जाता है; इसमें प्लगइन को मिले दूसरे दायरे भी हो सकते हैं, पर इसे सिर्फ़ `public` और `prefs` से जुड़े method स्वीकार करते हैं; हर दूसरा method इसे मना करता है। फ़्रेम के पास यह कभी नहीं होता: होस्ट पेज कॉल आगे भेजता है। |

प्लगइन token किसी प्रशासन method तक कभी नहीं पहुँच सकता, उसका दायरा कुछ भी हो
([ADR-0003](https://github.com/eveyproject/evey/blob/master/docs/adr/0003-plugin-scoped-tokens.md),
[ADR-0012](https://github.com/eveyproject/evey/blob/master/docs/adr/0012-plugin-token-deny-by-default.md))।

## फ़ाइलें फिर से बनाना { #regeneration }

योगदान करने वालों के लिए: बनाई गई फ़ाइलें protobuf परिभाषाओं से फिर से बनाई जाती हैं।
`sync.py` `public/streaming.swagger.json` को नहीं छूता; उसे हाथ से, उन route के साथ
बदला जाता है जिन्हें वह बताती है।

```bash
buf generate --template buf.gen.local.yaml
python3 docs/api/sync.py
```

<!-- sources
session token, api key, plugin token: internal/adapters/driving/grpcapi/interceptors/auth.go - authenticate, authenticateAPIKey, authorizePluginToken
plugin token: internal/app/plugin/token_service.go - PluginTokenTTL ; internal/pkg/auth/plugin_jwt.go - AllowedPluginScopes ; docs/adr/0003-plugin-scoped-tokens.md ; docs/adr/0012-plugin-token-deny-by-default.md
stream token: internal/adapters/driving/http/stream_token_handler.go ; internal/adapters/driving/http/helpers.go - tokenRedactMiddlewareFn, jwtQueryAllowed
generation: docs/api/sync.py ; buf.gen.local.yaml ; streaming spec: internal/contractguard/streaming_spec_test.go
-->
