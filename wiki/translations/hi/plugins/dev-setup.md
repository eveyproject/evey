---
source_sha: 348cedd76f2222d6a6f0948061dd9023e684d2d01be9be145e828b535ca73a3c
reviewed: true
---
# प्लगइन लिखना { #writing-a-plugin }

यह पेज डेवलपर को Evey के clone से शुरू करके लोकल सर्वर पर चलते प्लगइन तक, और
फिर एक सिग्नेचर वाले पैकेज तक ले जाता है जिसे दूसरे एडमिन इंस्टॉल कर सकें।
[सेक्शन 3](#3-your-first-plugin-step-by-step) का ट्यूटोरियल बुनियादी उदाहरण है; बाकी
हिस्सा रेफ़रेंस है, जिस पर आप बार-बार लौटेंगे। कॉल और फ़ील्ड खुद
[प्लगइन API संदर्भ](api-reference.md) में हैं।

```mermaid
flowchart LR
  subgraph server["Evey सर्वर"]
    host["HostService<br/>हर कॉल को बताई गई<br/>अनुमतियों से जाँचता है"]
    ui["वेब इंटरफ़ेस<br/>प्लगइन स्लॉट"]
  end
  subgraph plugin["प्लगइन, अपने सैंडबॉक्स में"]
    backend["PluginService<br/>आपका बैकएंड प्रोसेस"]
    front["फ़्रंटएंड मॉड्यूल<br/>अलग iframe"]
  end
  backend <-->|"Unix socket पर gRPC"| host
  front <-->|"postMessage पुल"| ui
  host -->|"Fetch: सिर्फ़ बताए गए होस्ट"| net(("इंटरनेट"))
```

प्लगइन एक ZIP है, जिसके root फ़ोल्डर में एक `plugin.yaml` होता है, और एक बैकएंड प्रोसेस,
जिसे सर्वर एक सैंडबॉक्स में शुरू करता है। यह प्रोसेस एक Unix socket पर एक छोटी
gRPC सर्विस देता है और दूसरे socket पर सर्वर को वापस कॉल करता है। चाहे तो वह एक
इंटरफ़ेस मॉड्यूल भी साथ ला सकता है, जो पेज के एक सैंडबॉक्स वाले फ़्रेम में बनता
है। इंटरनेट से वह सिर्फ़ सर्वर के ज़रिए संपर्क करता है, और सिर्फ़ उन होस्ट से
जो उसने बताए हैं।

## 1. पहले से क्या चाहिए { #1-prerequisites }

| टूल | क्यों |
|---|---|
| Go 1.27, pnpm के साथ Node.js 22, Compose के साथ Docker | डेवलपमेंट स्टैक (`make dev`) सर्वर और वेब ऐप बनाता है। |
| `bubblewrap` (`bwrap`) | सिर्फ़ `bubblewrap` और `strict` सैंडबॉक्स मोड के लिए। डिफ़ॉल्ट `auto` मोड Landlock इस्तेमाल करता है और kernel 5.13 या नए पर उसे कुछ नहीं चाहिए। |
| [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) | पैकेज बाँटने से पहले उस पर सिग्नेचर करने के लिए ([सेक्शन 7](#7-sign-your-plugin))। डेवलपमेंट के लिए ज़रूरी नहीं। |

अपने प्लगइन की भाषा चुनें। entrypoint बताता है कि उसे क्या चलाता है: इमेज का कोई runtime (`node main.js`, `python3 main.py`, `java -jar plugin.jar`, `dotnet plugin.dll`) या पैकेज के साथ आने वाला binary (`go`, `native-binary` अनुमति के साथ)। डिफ़ॉल्ट इमेज में Python, Node.js, PHP, Ruby और Lua हैं; `-nodejs` इमेज में Python और Node.js रहते हैं और `-lean` इमेज में सिर्फ़ Python रहता है। कोई भी दूसरा runtime इमेज में जोड़ा जाता है ([नीचे देखें](#a-runtime-the-image-does-not-carry))। जिस प्लगइन का entrypoint ऐसी कमांड बताता है जो इमेज में नहीं है और जिसे उसका पैकेज भी साथ नहीं लाता, वह इंस्टॉल के समय मना कर दिया जाता है।

हर इमेज प्लगइन को क्या देती है, `language` के हिसाब से:

| `language` | इमेज | interpreter | इमेज से मिलने वाला gRPC | पैकेज क्या लाता है |
|---|---|---|---|---|
| `python` | डिफ़ॉल्ट, `-nodejs`, `-lean` | Python 3.13 | `grpcio`, `protobuf` | अपना कोड। सर्वर जनरेट किए हुए stub entrypoint के बगल में कॉपी करता है। |
| `nodejs` | डिफ़ॉल्ट, `-nodejs` | 0.1.24 से Node.js 24, 0.1.23 तक 20 | `@grpc/grpc-js` 1.14.7, `@grpc/proto-loader` 0.8.1, 0.1.9 से | अपना कोड। 0.1.8 तक, दोनों gRPC मॉड्यूल अपने `node_modules` में। |
| `php` | डिफ़ॉल्ट | PHP 8.4 | कोई नहीं | एक gRPC implementation और उससे बने stub। |
| `ruby` | डिफ़ॉल्ट | Ruby 3.3 | कोई नहीं | एक gRPC implementation और उससे बने stub। |
| `lua` | डिफ़ॉल्ट | Lua 5.4 | कोई नहीं | एक gRPC implementation और उससे बने stub। |
| `bash`, `sh` | तीनों | bash 5.2, dash | कोई नहीं | जो भी gRPC socket को सर्व करे। |
| `go` | तीनों | कोई नहीं, compiled | ज़रूरी नहीं | एक static binary, `native-binary` अनुमति के साथ। |

Node.js तालिका में लिखी long-term support लाइन की आधिकारिक बाइनरी है, जो इमेज के build में पिन की गई है।
बाकी interpreter और Python मॉड्यूल उस Debian रिलीज़ के पैकेज हैं जिस पर इमेज बनती है, इसलिए उनके
major वर्ज़न सिर्फ़ उसी रिलीज़ के साथ बदलते हैं। Node.js के दोनों मॉड्यूल
`docker/plugin-runtime-node/package.json` में पिन किए गए हैं। इनमें से कोई भी लोड न हो तो
इमेज का build फ़ेल हो जाता है, इसलिए कोई इमेज इस तालिका के वादे के बिना बाहर नहीं आती।

gRPC अनुबंध एक ही फ़ाइल है: `proto/plugin/v1/plugin_api.proto`। सिर्फ़ Python SDK
जनरेट किए हुए stub के साथ आता है; `sdk/<language>/` में बाकी भाषाओं के पास `.proto` है। प्लगइन
शुरू होने पर सर्वर आपकी भाषा की फ़ाइलें आपके entrypoint के बगल में कॉपी कर देता है।
इमेज Python प्लगइन को `grpcio` देती है, इसलिए उन्हें कुछ पैक नहीं करना पड़ता। `nodejs`
और `full` इमेज इसी तरह Node.js प्लगइन को `@grpc/grpc-js` और `@grpc/proto-loader` देती हैं।
0.1.8 तक की इमेज ऐसा नहीं करतीं: जिस Node.js प्लगइन को उन पर भी चलना है, वह दोनों को अपने
पैकेज के `node_modules` में रखे, और जो इमेज पर निर्भर है वह इसे `min_evey_version` से बताए।
पैकेज में दिया गया `node_modules` हमेशा इमेज वाले से पहले लिया जाता है। किसी और भाषा के लिए `protoc` से stub बनाएँ और उन्हें ZIP में रखें:

```bash
protoc --proto_path=proto \
       --<lang>_out=OUT_DIR --grpc_<lang>_out=OUT_DIR \
       proto/plugin/v1/plugin_api.proto
```

`make plugin-sdk` साथ आने वाले stub फिर से बनाता है; हर `sdk/<lang>/README.md`
बताता है कि उस भाषा को कौन सा gRPC प्लगइन चाहिए।

### ऐसा runtime जो इमेज में नहीं है { #a-runtime-the-image-does-not-carry }

runtime को ऐसी इमेज में इंस्टॉल करें जो Evey की इमेज के ऊपर बनी हो, और अपनी `compose.yaml` में वही इमेज इस्तेमाल करें। सर्वर अपने `PATH` की किसी भी कमांड को शुरू कर देता है, इसलिए बाकी कुछ नहीं बदलता। दो उदाहरण: `.jar` के रूप में आने वाले प्लगइन के लिए JRE, और `.dll` के रूप में आने वाले प्लगइन के लिए .NET runtime:

```dockerfile title="Dockerfile"
FROM eveyproject/evey:latest

# Java: plugins shipped as a .jar, started by "java -jar plugin.jar"
# (the JRE's install script links its manual page, a slim image has no man1)
RUN mkdir -p /usr/share/man/man1 \
    && apt-get update && apt-get install -y --no-install-recommends openjdk-21-jre-headless \
    && rm -rf /var/lib/apt/lists/*

# .NET: plugins shipped as a .dll, started by "dotnet plugin.dll"
RUN curl -fsSL https://packages.microsoft.com/config/debian/13/packages-microsoft-prod.deb -o /tmp/ms.deb \
    && dpkg -i /tmp/ms.deb && rm /tmp/ms.deb \
    && apt-get update && apt-get install -y --no-install-recommends dotnet-runtime-8.0 \
    && rm -rf /var/lib/apt/lists/*
```

प्लगइन का manifest अपने entrypoint में runtime का नाम देता है। `.jar` या `.dll` को static analysis नहीं पढ़ सकता, इसलिए पैकेज `native-binary` घोषित करता है, ठीक compiled Go प्लगइन की तरह:

```yaml title="plugin.yaml"
language: java                  # a label: no stubs are copied for it
entrypoint: java -jar plugin.jar
permissions:
  - native-binary
```

पैकेज अपना gRPC implementation साथ लाता है (`.jar` के अंदर grpc-java, `.dll` के फ़ोल्डर में Grpc.Net)। sandbox में प्लगइन को सामान्य सिस्टम डायरेक्टरी के अलावा runtime की इंस्टॉल डायरेक्टरी दिखती है, अगर वह `/opt` के अंदर हो, और `/etc` की वे डायरेक्टरी दिखती हैं जिन तक runtime का पैकेज लिंक करता है (`/etc/alternatives`, `/etc/java-21-openjdk`), इससे ज़्यादा कुछ नहीं। सिस्टम डायरेक्टरी के बाहर किसी और जगह इंस्टॉल किया गया runtime, या ऐसी डायरेक्टरी में इंस्टॉल किया गया runtime जिसमें प्लगइन या सर्वर भी रहते हों, मना कर दिया जाता है: उसे `/usr` के अंदर या `/opt` के अंदर उसकी अपनी डायरेक्टरी में इंस्टॉल करें। JVM और .NET का garbage collector अपना heap प्लगइन की मेमोरी सीमा (**संसाधन सीमाएँ** में **अधिकतम मेमोरी (MiB)**) के हिसाब से तय करते हैं, होस्ट की मेमोरी के हिसाब से नहीं; Java के लिए entrypoint पर लिखा `-Xmx` फिर भी पहले गिना जाता है।

## 2. Evey को लोकल चलाएँ { #2-bring-up-evey-locally }

```sh
git clone git@github.com:eveyproject/evey.git
cd evey
cp .env.dev.example .env.dev   # फिर MEDIA_DIR, EVEY_DB_PASSWORD, MEILI_MASTER_KEY सेट करें
make setup                      # एक बार: /etc/hosts में evey.test जोड़ता है
make dev                        # postgres, meilisearch, सर्वर (Air), वेब ऐप (Vite)
```

`https://evey.test` खोलें। पहली बार चलाने पर सेटअप विज़ार्ड एडमिन खाता बनाता है,
जैसा [पहला सेटअप](../getting-started/first-setup.md) में बताया गया है। इस dev stack
में प्लगइन की फ़ाइलें `./plugins/<plugin-id>/` में जाती हैं, जो कंटेनर में
`/data/plugins` के रूप में mount होता है।

## 3. आपका पहला प्लगइन, कदम-दर-कदम { #3-your-first-plugin-step-by-step }

उदाहरण `examples/plugins/nodejs-example` सबसे छोटा पूरा प्लगइन है: यह
`PluginService` देता है, `HostService` से जुड़ता है, और सर्वर के शुरू करने पर
अपने लॉग में एक लाइन लिखता है। हम इसे कॉपी करते हैं, एक चीज़ बदलते हैं, और इसे
इंस्टॉल करते हैं।

1. **उदाहरण कॉपी करें।**

    ```sh
    cp -r examples/plugins/nodejs-example ~/hello-plugin
    cd ~/hello-plugin
    ```

2. **इसे एक नाम दें।** `plugin.yaml` बदलें:

    ```yaml title="plugin.yaml"
    name: hello-plugin          # अनोखा, kebab-case
    kind: plugin
    version: 1.0.0              # semver: हर अपलोड पर इसे बढ़ाएँ
    description: Says hello in its log
    author: you
    language: nodejs            # वह runtime जो सर्वर में होना चाहिए
    entrypoint: node main.js    # वह कमांड लाइन जो सर्वर चलाता है
    permissions:
      - api.library             # बैकएंड को मीडिया आइटम पढ़ने देता है
    ```

    `language` सर्वर को बताता है कि कौन से stub कॉपी करने हैं; `entrypoint`
    वह है जो सर्वर प्लगइन के फ़ोल्डर में, अगले कदम वाले environment के साथ
    चलाता है। उसका पहला शब्द इमेज की कोई कमांड (`node`) या पैकेज की कोई फ़ाइल
    होता है।

3. **`main.js` पढ़ें।** सर्वर प्रोसेस को तीन वेरिएबल देता है:
   `EVEY_PLUGIN_ID`, `EVEY_PLUGIN_SOCK` (वह socket जिस पर *आपके* प्रोसेस को सुनना
   है, `PluginService` देते हुए) और `EVEY_HOST_SOCK` (वह socket जिससे आप
   `HostService` को कॉल करने के लिए जुड़ते हैं)। उदाहरण `plugin_api.proto` को
   अपने ही फ़ोल्डर से लोड करता है, जहाँ सर्वर ने उसे कॉपी किया, और
   `PluginService` के पाँच method लागू करता है। `Initialize` में संदेश बदलें:

    ```js title="main.js (excerpt)"
    Initialize(call, callback) {
      hostLog("LOG_LEVEL_INFO", `hello from ${process.env.EVEY_PLUGIN_ID}`);
      callback(null, { success: true });
    },
    ```

    नया कोड किसी इवेंट का पेलोड `payload_json` से और उसकी तारीख
    `occurred_at` से पढ़ता है, और टाइप किए गए फ़ील्ड में या
    `result_json` में जवाब देता है; `google.protobuf.Struct` फ़ील्ड
    deprecated हैं, पर अब भी भरे और पढ़े जाते हैं। जो प्लगइन उनमें से
    कोई भेजता है, उसके कार्ड पर **पुराना API** बैज लगता है ([टाइप और
    deprecated फ़ील्ड](api-reference.md#types-and-deprecated-fields))।

4. **ZIP बनाएँ।** manifest आर्काइव के root में होना चाहिए, किसी सब-फ़ोल्डर में
   नहीं:

    ```sh
    zip -r ../hello-plugin.zip . -x ".*"
    ```

5. **इंस्टॉल करें।** **एडमिन → प्लगइन** में **प्लगइन इंस्टॉल करें** खोलें, ZIP
   चुनें और **पूर्वावलोकन और इंस्टॉल** दबाएँ: पूर्वावलोकन `api.library` और
   स्थैतिक विश्लेषण का नतीजा दिखाता है। API से यही अपलोड ऐसे होता है:

    ```sh
    curl -F "plugin=@hello-plugin.zip" \
         -H "Authorization: Bearer $EVEY_TOKEN" \
         https://evey.test/api/v1/admin/plugins/upload
    ```

6. **लॉग पढ़ें।** प्लगइन के कार्ड पर **लॉग** वह लाइन दिखाता है जो `Initialize`
   ने लिखी। `docker compose logs evey` में उसी शुरुआत का सर्वर वाला हिस्सा
   प्लगइन की id के साथ मिलता है।

7. **बार-बार सुधारें।** कोड बदलें, `version` बढ़ाएँ, फिर से ZIP बनाएँ और कार्ड पर
   **स्रोत से अपडेट करें…** इस्तेमाल करें। उसी या कम वर्ज़न वाला अपलोड मना कर
   दिया जाता है; manifest में कोई नई अनुमति हो, तो मंज़ूरी का कदम आता है, जिसे
   एडमिन को स्वीकार करना होता है।

आपके पास अब बैकएंड का पूरा अनुबंध है। यहाँ से प्लगइन तीन दिशाओं में बढ़ता है:
सर्वर को कॉल करना (`HostService`, सेक्शन 4), इंटरफ़ेस बनाना (सेक्शन 5), और
इंटरनेट तक पहुँचना (सेक्शन 6)।

## 4. बैकएंड से सर्वर को कॉल करें { #4-call-the-server-from-the-backend }

हर `HostService` कॉल के साथ प्लगइन की पहचान जाती है: सर्वर socket से जुड़े
प्रोसेस को उसके PID से जाँचता है, और एक interceptor हर वह कॉल मना कर देता है
जिसकी अनुमति manifest में नहीं बताई गई। तीन समूहों को किसी अनुमति की ज़रूरत नहीं:

- `Log` प्लगइन के लॉग में लिखता है, जो उसके कार्ड पर दिखता है;
- `GetConfig` वे मान पढ़ता है जो एडमिन ने **कॉन्फ़िग** में सेट किए (जो
  `config_schema` में बताए गए हैं); `SetConfig` से प्लगइन वहाँ अपनी कुंजियाँ रख
  सकता है;
- `GetData` / `SetData` / `DeleteData` / `ListDataKeys` प्लगइन का निजी
  key/value स्टोर है, जो अनइंस्टॉल करने पर मिट जाता है। यह बिना एन्क्रिप्शन
  के रखा जाता है: कोई क्रेडेंशियल secret चिह्नित कॉन्फ़िग फ़ील्ड में रखें
  (`type: password` या `secret: true`), जिसे सर्वर एन्क्रिप्ट करके रखता है।

`GetMediaItem` और `ListMediaItems` को `api.library` या `media.read` चाहिए;
`Fetch` को `network` चाहिए, `FetchLan` को `network.lan` और
`ImportWatchHistory` को `history.import`। पूरी तालिका, उन method के साथ जो अनुबंध में बताए गए
हैं पर अभी दिए नहीं जाते, [प्लगइन API संदर्भ](api-reference.md#hostservice-what-the-plugin-can-call)
में है।

## 5. इंटरफ़ेस जोड़ें { #5-add-an-interface }

इंटरफ़ेस एक JavaScript मॉड्यूल है जिसे पेज एक सैंडबॉक्स वाले फ़्रेम में लोड करता
है, उन स्लॉट में से किसी एक में जिनकी सर्वर अनुमति देता है। बताएँ कि फ़ाइलें कहाँ
हैं और मॉड्यूल कहाँ जाएगा:

```yaml title="plugin.yaml"
web_root: dist               # वह फ़ोल्डर जो static फ़ाइलों के रूप में दिया जाता है
frontend:
  - slot: home.section       # स्लॉट की सूची देखें
    src: dist/index.js       # web_root के अंदर होना चाहिए
```

मॉड्यूल को एक `window.evey` bridge मिलता है: `evey.onInit` उसे प्लगइन का
कॉन्फ़िगरेशन, भाषा, थीम और वह जगह देता है जहाँ वह दिखा है; `evey.resize`,
`evey.toast` और `evey.navigate` तय सीमाओं के अंदर पेज पर काम करते हैं; और जब
manifest `prefs` या `public` बताता है, तो `evey.prefs.*` और `evey.media.*` एक कम
समय वाले token से सर्वर तक पहुँचते हैं, जिसे होस्ट उस फ़्रेम के लिए रखता है।
[evey-plugin-weather](https://github.com/eveyproject/evey-plugin-weather) build step वाला एक पूरा विजेट है;
`examples/plugins/data-demo` `prefs`, `public` और `admin.nav` स्लॉट दिखाता है। bridge
और स्लॉट [प्लगइन API संदर्भ](api-reference.md#frontend-api) में बताए गए हैं।

जो प्लगइन सिर्फ़ जानकारी और कुछ बटन दिखाता है, वह मॉड्यूल के बिना भी चल सकता है:
वह स्लॉट को `sdui` के नीचे घोषित करता है, अनुरोध का जवाब एक JSON दस्तावेज़ से
देता है, और हर ऐप उसे अपने कॉम्पोनेंट से बनाता है, टीवी भी। देखें
[नेटिव इंटरफ़ेस](native-ui.md)।

## 6. इंटरनेट तक पहुँचें { #6-reach-the-outside-world }

प्लगइन का प्रोसेस हर उस मोड में इंटरनेट की ओर कोई socket नहीं खोल
सकता जिसमें लॉन्चर चलता है (लॉन्चर के बिना `basic` सिर्फ़ `execve` को रोकता है)। इंटरनेट तक पहुँचने का एकमात्र तरीका `HostService` का `Fetch` कॉल है: सर्वर लक्ष्य को
manifest से मिलाकर जाँचता है, फिर request खुद भेजता है।

```yaml title="plugin.yaml"
permissions:
  - network
external_fetch:
  - api.open-meteo.com       # सिर्फ़ होस्ट का नाम: न scheme, न wildcard, न IP
```

`external_fetch` के बिना `network` इंस्टॉल के समय मना कर दिया जाता है। चलते समय
broker `http` और `https`, `GET` और `HEAD` स्वीकार करता है, 20 सेकंड के अंदर 8 MiB
तक के जवाब लेता है, और निजी या आरक्षित पतों को मना करता है, redirect के ज़रिए भी।
इंटरफ़ेस के फ़्रेम को वही होस्ट सूची उसके `connect-src` के रूप में मिलती है,
इसलिए विजेट उन होस्ट को सीधे `https` पर कॉल कर सकता है। नियम
[अनुमतियाँ और स्लॉट](security-model.md#external-fetch-rules) में हैं।

!!! note "होस्ट एडमिन के साथ एक अनुबंध हैं"
    एडमिन अपडेट के समय और सुरक्षा डैशबोर्ड पर होस्ट की सूची देखता है, और अपडेट पर हर नए होस्ट को
    मंज़ूरी देनी होती है। सूची में सिर्फ़ वही रखें जिसकी प्लगइन को ज़रूरत है, और
    अपनी README में बताएँ कि हर होस्ट को क्या मिलता है।

### एडमिन के नेटवर्क के सर्वर { #servers-of-the-administrators-network }

`Fetch` निजी पतों को मना करता है, इसलिए जो प्लगइन एडमिन के अपने नेटवर्क के
सर्वरों (कोई Jellyfin, कोई Plex, कोई NAS) से बात करता है, वह इसकी जगह `network.lan`
बताता है। manifest किसी होस्ट का नाम नहीं लेता: कौन-से सर्वर, यह एडमिन का चुनाव
है, जो इंस्टॉल के बाद प्लगइन के कार्ड पर किया जाता है। हर सर्वर एक *source* है:
एक लेबल, एक पता, एक API कुंजी और उसे भेजने का तरीका, और वैकल्पिक रूप से उसका
प्रकार (`jellyfin`, `plex`, या खाली, यदि प्लगइन खुद पता लगाता है)। एडमिन कई दे
सकता है।

```yaml title="plugin.yaml"
permissions:
  - network.lan
```

फिर प्लगइन `FetchLan` को एक path के साथ कॉल करता है, कभी URL के साथ नहीं, और
उस source के `source_id` के साथ जिसे पढ़ना है; सर्वर scheme, होस्ट, port और कुंजी
जोड़ता है। `history.users` और `history.export` इवेंट अपने payload में `source_id`
(और `server_kind`) देते हैं। खाली `source_id` केवल तब चलता है जब प्लगइन के पास
ठीक एक source हो; कई होने पर कॉल `FAILED_PRECONDITION` ("several sources: say which
one") लौटाता है:

```js title="main.js (excerpt)"
host.FetchLan({ source_id: payload.source_id, path: "/System/Info", method: "GET", headers: { Accept: "application/json" } }, (err, res) => {
  if (err && err.code === grpc.status.FAILED_PRECONDITION) {
    // अभी कोई सर्वर नहीं दिया गया, या उसका पता बदल गया: एडमिन को बताएँ
  }
});
```

प्लगइन को कभी पता नहीं चलता कि कोई सर्वर कहाँ है या उसकी कुंजी क्या है, इसलिए वह
उन्हें कहीं और नहीं भेज सकता। अपनी README में बताएँ कि प्लगइन किस सर्वर की
अपेक्षा करता है, उसे कौन-सी कुंजी चाहिए (API कुंजी, token) और वह हेडर में जाती
है या क्वेरी पैरामीटर में, ताकि एडमिन फ़ॉर्म सही भरे। जब तक कोई सर्वर नहीं दिया
जाता, हर कॉल `FAILED_PRECONDITION` लौटाता है: loop में दोबारा कोशिश करने के बजाय
यह स्थिति दिखाएँ। किसी source को रद्द करने पर होस्ट उसका import mapping और आख़िरी
रिपोर्ट भूल जाता है। नियम, सीमाएँ और error code
[अनुमतियाँ और स्लॉट](security-model.md#lan-destination-rules) में हैं।

## 7. अपने प्लगइन पर सिग्नेचर करें { #7-sign-your-plugin }

!!! info "सिग्नेचर क्या साबित करता है"
    सिग्नेचर बताता है कि एडमिन जो ZIP इंस्टॉल करता है, वह बाइट-दर-बाइट वही है
    जो **आपने** प्रकाशित किया। आपकी public key पैकेज के अंदर चलती है (ZIP की जड़ में
    `cosign.pub`), और Evey इंस्टॉल के समय उसका fingerprint प्लगइन पर पिन कर देता
    है: किसी और कुंजी से साइन किया हुआ, या अब साइन न किया हुआ अपडेट तब तक मना
    रहता है जब तक एडमिन बदलाव स्वीकार नहीं करता। यह इस बारे में कुछ नहीं कहता कि
    प्लगइन क्या करता है: अनुमतियाँ, होस्ट
    और पूर्वावलोकन का विश्लेषण फिर भी लागू होते हैं। Evey इसे offline और अपने
    प्रोसेस के अंदर जाँचता है (ZIP के SHA-256 पर ECDSA P-256, वही फ़ॉर्मैट जो
    `cosign sign-blob --key` बनाता है): सर्वर पर न `cosign` binary, न नेटवर्क, न
    transparency log।

[cosign](https://docs.sigstore.dev/cosign/system_config/installation/) सिर्फ़ आपकी मशीन पर
चाहिए।

cosign 2 इस्तेमाल करें: cosign 3 साइनिंग कॉन्फ़िगरेशन के बिना
`--tlog-upload=false` को अस्वीकार करता है, और Evey का फ़ॉर्मैट नीचे दिए गए
कमांड से ही जाँचा जाता है।

1. **एक बार: कुंजी का जोड़ा बनाएँ।**

    ```sh
    # एक असली passphrase चुनें; cosign.key निजी रहती है, इसे कभी commit न करें
    COSIGN_PASSWORD="your-passphrase" cosign generate-key-pair
    # -> cosign.key (निजी) और cosign.pub (वह फ़ाइल जो आप बाँटते हैं)
    ```

2. **हर रिलीज़ पर: अपनी public key प्लगइन की जड़ में रखें, ZIP बनाएँ, फिर
   साइन करें**, ठीक उसी फ़ाइल पर जो आप बाँटेंगे।

    ```sh
    cp cosign.pub hello-plugin/cosign.pub
    cd hello-plugin && zip -r ../hello-plugin.zip . && cd ..

    COSIGN_PASSWORD="your-passphrase" cosign sign-blob \
      --key cosign.key --tlog-upload=false --yes \
      --output-signature hello-plugin.zip.sig \
      hello-plugin.zip
    ```

3. **भेजने से पहले जाँचें**, उसी जाँच से जो सर्वर करता है:

    ```sh
    cosign verify-blob --key cosign.pub --signature hello-plugin.zip.sig \
      --insecure-ignore-tlog hello-plugin.zip      # -> Verified OK
    ```

4. **दोनों फ़ाइलें एक साथ प्रकाशित करें**: `hello-plugin.zip` (आपकी public key
   उसके अंदर है) और `hello-plugin.zip.sig`, एक-दूसरे के बगल में, ताकि URL से
   इंस्टॉल करने पर सिग्नेचर `<url>.sig` पर मिल जाए। कुंजी का fingerprint
   (`sha256:...`, जिसे Evey प्लगइन के कार्ड पर दिखाता है) अपने README और रिलीज़
   नोट में रखें, ताकि एडमिन कुंजी पर भरोसा करने से पहले उसे मिला सकें।

जिस सर्वर पर प्लगइन इंस्टॉल होता है, वहाँ एडमिन **एडमिन → प्लगइन** में ZIP चुनता है
और **हस्ताक्षर फ़ाइल (.zip.sig, वैकल्पिक)** में उसकी `.zip.sig`; API से, सिग्नेचर
अपलोड का `sig` फ़ील्ड है। Evey पैकेज को उसी कुंजी से जाँचता है जो वह साथ लाता है
और इनमें से एक दिखाता है:

- **<प्रकाशक> द्वारा हस्ताक्षरित**: कुंजी इंस्टेंस की **भरोसेमंद प्रकाशक** सूची में
  है।
- **हस्ताक्षरित - अज्ञात कुंजी sha256:...**: सिग्नेचर सही है, पर कुंजी पर अभी
  भरोसा नहीं किया गया। एक क्लिक, **इस कुंजी पर भरोसा करें**, उसे एक नाम के साथ
  सूची में जोड़ देता है।
- **हस्ताक्षर रहित**, या **अमान्य हस्ताक्षर**।

आगे क्या हो, यह नीति तय करती है: `EVEY_PLUGINS_COSIGN_POLICY=enforce` (डिफ़ॉल्ट)
सिर्फ़ भरोसेमंद कुंजियाँ मानती है, इसलिए बिना सिग्नेचर का पैकेज इंस्टॉल नहीं होता;
`warn` फ़ैसला दर्ज करती है और हर इंस्टॉल को जाने देती है। आपका प्लगइन इंस्टॉल
करने वाला एडमिन इंस्टॉल की झलक में आपकी कुंजी देखता है, वहीं एक क्लिक में उस पर
भरोसा करता है, फिर इंस्टॉल करता है। नीति चाहे जो हो, जिस अपडेट की कुंजी इंस्टॉल किए गए वर्ज़न से
अलग है, या जो सिग्नेचर छोड़ देता है, वह तब तक मना रहता है जब तक एडमिन अपडेट
डायलॉग में **प्रकाशक बदल गया है, मैं नई कुंजी स्वीकार करता हूँ** पर टिक नहीं
करता। `EVEY_PLUGINS_COSIGN_PUBLIC_KEY` वैकल्पिक है: वह शुरू होते समय भरोसे की सूची
में एक कुंजी जोड़ती है (सर्वर संचालक की कुंजी के रूप में चिह्नित)।

आम गलतियाँ:

- **ZIP में कोई भी बदलाव सिग्नेचर को अमान्य कर देता है**, वही फ़ाइलें दोबारा ZIP करने से
  भी। वही फ़ाइल साइन करें जो आप बाँटते हैं, और हर वर्ज़न पर फिर से साइन करें।
- **एक वर्ज़न से अगले तक वही कुंजी रखें।** नई कुंजी, आपको इंस्टॉल कर चुके हर
  एडमिन के लिए, एक नया प्रकाशक है: उससे उसे स्वीकार करने को कहा जाएगा। कुंजी
  जानबूझकर बदलें, और रिलीज़ नोट में बताएँ।
- **सिर्फ़ ECDSA P-256 कुंजियाँ मानी जाती हैं**, जो `cosign
  generate-key-pair` बनाता है। keyless signing और KMS reference नहीं जाँचे जाते।
- ZIP में `cosign.pub` के बिना `.sig`, या इसका उल्टा, **हस्ताक्षर रहित** गिना जाता है।
- गलत कुंजी, छेड़ा गया ZIP और न मिलने वाली `.sig`, तीनों फ़ेल सिग्नेचर माने जाते
  हैं: `enforce` में इंस्टॉल या अपडेट मना कर दिया जाता है।

## 8. इंस्टॉलर क्या जाँचता है, क्रम से { #8-what-the-installer-checks-in-order }

हर कदम पैकेज को मना कर सकता है; एडमिन को कारण दिखता है, और सर्वर के लॉग में
विस्तार होता है।

1. **Manifest।** `plugin.yaml` सीधे ZIP से पढ़ा जाता है: ज़रूरी फ़ील्ड, semver,
   जानी-पहचानी अनुमतियाँ और क्षमताएँ, अनुमति वाली सूची में मौजूद स्लॉट,
   `external_fetch` की एंट्री जो सिर्फ़ होस्ट के नाम हों, और `frontend` बताया हो
   तो `web_root` मौजूद हो। entrypoint शुरू हो सकना चाहिए: उसका पहला शब्द पैकेज की
   फ़ाइल या इमेज की कमांड हो, और shebang से शुरू होने वाली स्क्रिप्ट
   (`entrypoint: main.py`) को उसकी `language` का interpreter इमेज में चाहिए।
2. **वर्ज़न और नई अनुमतियाँ।** पहले से इंस्टॉल प्लगइन के लिए नया वर्ज़न ऊँचा होना
   चाहिए, और कोई भी नई अनुमति, क्षमता, स्लॉट या होस्ट इंस्टॉल को यहीं रोक देता है,
   जब तक एडमिन फ़र्क को मंज़ूरी न दे (अपलोड route पर
   `accept_permission_changes=true`)।
3. **सिग्नेचर और hash।** सिग्नेचर उस `cosign.pub` से जाँचा जाता है जो पैकेज के
   अंदर है, जब तक नीति `off` न हो; फ़ेल होने पर रोक सिर्फ़ `enforce` में लगती है। ZIP का hash दर्ज किया जाता है, और पहले
   देखा गया अपडेट लागू करते समय फिर से जाँचा जाता है।
4. **Extraction**, एक अस्थायी फ़ोल्डर में: ज़्यादा से ज़्यादा 5,000 एंट्री, हर
   फ़ाइल 100 MB, कुल 500 MB, compression ratio 100:1, कोई symbolic link नहीं, कोई
   रास्ता जो आर्काइव से बाहर जाए नहीं। जब तक आगे के सारे कदम पास न हों, अपडेट
   चल रहे वर्ज़न को कभी नहीं छूता।
5. **सिर्फ़ थीम के लिए:** stylesheet साफ़ करके वापस लिखी जाती है, और कोई मना
   किया गया पैटर्न मिलने वाली `theme.js` पैकेज को मना करवा देती है।
6. हर टेक्स्ट फ़ाइल का **स्थैतिक विश्लेषण**: कोई गंभीर बात मिले तो पैकेज मना होता
   है; `deserialization` और `obfuscation` चेतावनियाँ भी उसे मना करवाती हैं, और
   `native_code`, compiled binary और अंदर रखे आर्काइव उसे मना करवाते हैं, जब तक
   manifest `native-binary` न बताए।
7. **सहेजना और शुरू करना।** अस्थायी फ़ोल्डर अपनी जगह पर रख दिया जाता है, डेटाबेस
   में लाइन लिखी जाती है, और प्रोसेस शुरू होता है।

विश्लेषण किन चीज़ों को खोजता है, इसकी सूची
[प्लगइन सैंडबॉक्स और ख़तरा मॉडल](../SECURITY.md#static-analysis) में है। विश्लेषण से
पहले comment हटा दिए जाते हैं, इसलिए comment में बंद की गई लाइन दर्ज नहीं होती।

## 9. आपका प्रोसेस किन सीमाओं में चलता है { #9-what-your-process-runs-under }

सर्वर प्रोसेस को कम CPU प्राथमिकता के साथ शुरू करता है, मेमोरी की सीमा, प्रोसेस
और thread की संख्या की सीमा, और उसके फ़ोल्डर के आकार की सीमा के साथ; एक
निगरानी करने वाला हिस्सा इन्हें पार करने वाले प्लगइन को रोक देता है। डिफ़ॉल्ट
256 MiB, 64 प्रोसेस और 100 MiB हैं, जिन्हें एडमिन **एडमिन → प्लगइन → संसाधन
सीमाएँ** में बदल सकता है। `subprocess` अनुमति के बिना प्रोसेस child process शुरू
नहीं कर सकता, भाषा कोई भी हो; thread काम करते हैं।

हर उस मोड में जिसमें लॉन्चर चलता है, सैंडबॉक्स फ़ाइल सिस्टम को प्लगइन के फ़ोल्डर तक सीमित रखता है और हर नेटवर्क socket
बंद रखता है (लॉन्चर के बिना `basic` सिर्फ़ `execve` को रोकता है)। कौन सा मोड लागू है, यह होस्ट पर निर्भर है, प्लगइन
पर नहीं: [प्लगइन सैंडबॉक्स और ख़तरा मॉडल](../SECURITY.md#sandbox-modes) इन्हें
बताता है, और [प्लगइन सैंडबॉक्स सेटअप](sandbox-deployment.md) एडमिन को बताता है कि
कौन सा चुनें।

## 10. प्लगइन का वितरण { #10-distribute-a-plugin }

कोई कैटलॉग नहीं है। प्लगइन को उसकी अपनी GitHub रिपॉज़िटरी की releases के
रूप में प्रकाशित करें: तब एडमिन रिपॉज़िटरी लिंक
`https://github.com/<owner>/<repo>` चिपकाकर उसे इंस्टॉल करता है, और प्लगइन
अपने अपडेट के लिए उस रिपॉज़िटरी को फ़ॉलो करता है
([अपने-आप अपडेट](../plugins.md#automatic-updates))। कहीं और से अपलोड या
लिंक किया गया ZIP भी इंस्टॉल होता है, पर किसी को फ़ॉलो नहीं करता।

- रिपॉज़िटरी का नाम `evey-plugin-<name>` रखें, या थीम के लिए
  `evey-theme-<name>`: इन प्रीफ़िक्स पर खोज से सारे प्लगइन मिल जाते हैं।
- हर release को `v` + manifest के `version` से टैग करें, और उसमें ठीक एक
  `.zip`, उसका `.sig` (सेक्शन 7) और उसका `.sha256` (`sha256sum` का आउटपुट)
  जोड़ें। `.sha256` न हो तो GitHub फ़ाइल के लिए जो डाइजेस्ट प्रकाशित करता है,
  वह इस्तेमाल होता है।
- एक release से दूसरी तक manifest का `name` वही रखें: इसी से अपडेट अपने
  प्लगइन से जुड़ता है। `display_name` को बेझिझक बदला जा सकता है।
- हर release को एक ही कुंजी से साइन करें। कोई release तभी अपने-आप इंस्टॉल
  होती है जब वह उस कुंजी से साइन हो जो Evey ने इंस्टॉल के समय दर्ज की थी और
  कुछ नया न माँगे; बिना साइन वाला प्लगइन हमेशा एडमिन का इंतज़ार करता है।
- जो release नई अनुमति, क्षमता, स्लॉट या होस्ट माँगती है, वह एडमिन की
  मंज़ूरी का इंतज़ार करती है: उसके नोट्स में कारण बताएँ।
  यही बात उस release पर लागू होती है जो manifest का `kind` या `language`
  बदलती है, और pre-release (`1.2.0-beta.1`) कभी अपने-आप इंस्टॉल नहीं होती।
- रिपॉज़िटरी का नाम बदलने या उसे ट्रांसफ़र करने में कोई दिक़्क़त नहीं: Evey उसे
  उसकी स्थायी GitHub id से फ़ॉलो करता है।
- अपने README में अनुमतियाँ और `external_fetch` होस्ट लिखें: एडमिन इंस्टॉल
  के समय अनुमतियाँ, और अपडेट के समय और सिक्योरिटी डैशबोर्ड में होस्ट देखता है,
  और उन्हें मंज़ूरी देनी होती है; वहाँ कोई अचानक बात होना इंस्टॉल ठुकराए जाने
  की सबसे पहली वजह है।

Evey प्रोजेक्ट के प्लगइन इसी तरह प्रकाशित होते हैं, एक release workflow के
साथ जिसे आप कॉपी कर सकते हैं:
[evey-plugin-weather](https://github.com/eveyproject/evey-plugin-weather/blob/main/.github/workflows/release.yml)
एक रीप्रोड्यूसिबल ZIP बनाता है, उसे रिपॉज़िटरी के secrets में रखी कुंजी से
साइन करता है, और वर्ज़न टैग पुश होने पर ZIP, `.sig` और `.sha256` प्रकाशित
करता है।

## 11. समस्या का हल { #11-troubleshooting }

| लक्षण | कारण | हल |
|---|---|---|
| `plugin (language "nodejs", entrypoint "node main.js") cannot run on this image: the entrypoint runs "node", which is neither installed in this image nor shipped by the plugin` | entrypoint जिस runtime का नाम देता है, वह इमेज में नहीं है। | डिफ़ॉल्ट या `-nodejs` इमेज इस्तेमाल करें, [runtime को इमेज में जोड़ें](#a-runtime-the-image-does-not-carry), या प्लगइन Python में लिखें। |
| `manifest: external_fetch entry "*.tmdb.org" is a wildcard - use explicit hostnames` | इंस्टॉल के समय wildcard मना हैं, कोई छूट नहीं। | हर ज़रूरी होस्ट का नाम लिखें (`api.tmdb.org`, `image.tmdb.org`)। |
| `manifest: frontend slot "admin.section" not allowed` | स्लॉट अनुमति वाली सूची से बाहर है। | [स्लॉट की सूची](api-reference.md#slots) से एक स्लॉट चुनें; एडमिन वाले हिस्से में `admin.nav` ही अकेला स्लॉट है। |
| `manifest: network permission requires non-empty external_fetch` | `network` बताया गया, पर होस्ट नहीं। | होस्ट जोड़ें, या अनुमति हटा दें। |
| `FetchLan` `FAILED_PRECONDITION` लौटाता है | प्लगइन को कोई सर्वर नहीं दिया गया, अनुमति रद्द कर दी गई (अनुमतियाँ बदलने वाला अपडेट उसे रद्द कर देता है), या सर्वर का नाम अब किसी दूसरे पते पर हल होता है। | प्लगइन के कार्ड पर सर्वर दें, या उसके नए पते की पुष्टि करें। |
| "वर्ज़न 1.0.0 पहले से इंस्टॉल है" (अपलोड `409` लौटाता है, कोड `plugin_version_installed`, या पुराने ZIP के लिए `plugin_version_older`) | ZIP में वही वर्ज़न है जो इंस्टॉल है, या उससे पुराना। | `version` को इंस्टॉल वर्ज़न से ऊपर बढ़ाएँ, या पहले अनइंस्टॉल करें। |
| `signature does not match the package and its signing key` | `.sig` किसी और कुंजी से बनी, या साइन करने के बाद ZIP बदला। | ठीक उसी ZIP को उस private key से फिर से साइन करें जो उसके अंदर वाली `cosign.pub` से मेल खाती है। |
| `plugin blocked: theme.js contains forbidden pattern` | थीम script की जाँच ने एक मना की गई API पकड़ी। | थीम सिर्फ़ `evey.theme.*` कॉल कर सकती है: देखें [थीम](../themes.md#what-the-scanner-refuses)। |
| लॉग `memory quota exceeded (... MB > ... MB)` पर ख़त्म होता है | निगरानी ने मेमोरी की सीमा पार होने पर प्लगइन रोक दिया। | मेमोरी का इस्तेमाल घटाएँ, या **संसाधन सीमाएँ** में **अधिकतम मेमोरी (MiB)** बढ़ाएँ। |
| `bwrap: ... permission denied` | Docker के अंदर `bubblewrap` मोड, जिसे कंटेनर की seccomp या AppArmor प्रोफ़ाइल रोकती है। | डिफ़ॉल्ट `auto` मोड रहने दें। वरना देखें [प्लगइन सैंडबॉक्स सेटअप](sandbox-deployment.md)। |
| इंटरफ़ेस मॉड्यूल नहीं दिखता | प्लगइन अक्षम है, स्लॉट की वर्तनी गलत है, या `src` `web_root` के अंदर नहीं है। | कार्ड की स्थिति, स्लॉट का नाम, और ब्राउज़र के नेटवर्क पैनल में `/api/v1/plugins/<id>/assets/...` request जाँचें। |

<!-- sources
runtimes, image variants: internal/adapters/driven/pluginrunner/runtime_availability.go - CheckEntrypoint, shebangInterpreters ; launcher_resolve.go - lookupLauncher, computeRuntimeReadPaths, runtimeRootExposable ; runner_start.go - resolveCommand, buildPluginEnv (JAVA_TOOL_OPTIONS, DOTNET_GCHeapHardLimit) ; runner_landlock.go - safeProcFiles ; internal/app/plugin/install.go - parseAndValidateManifest ; Dockerfile (RUNTIMES lean/nodejs/full) ; added runtimes measured by pluginrunner/runner_runtimes_test.go - TestRuntimeLaunchers (scripts/plugin-runtimes-itest.sh, testdata/runtimes/Dockerfile)
stubs copied at start, NODE_PATH: internal/adapters/driven/filesystem/plugin_fs.go - CopySDKStubs ; internal/adapters/driven/pluginrunner/runner_start.go ; sdk/python/README.md ; examples/plugins/nodejs-example/package.json
dev stack: DEV.md (Quick Start) ; Makefile - setup, dev ; docker-compose.yml (evey-data/plugins:/data/plugins)
example: examples/plugins/nodejs-example/main.js, plugin.yaml
env vars: internal/adapters/driven/pluginrunner/runner_start.go (EVEY_PLUGIN_ID, EVEY_PLUGIN_SOCK, EVEY_HOST_SOCK)
upload route, fields: internal/adapters/driving/http/plugin_asset_handler.go (plugin, sig, accept_permission_changes)
host RPC permissions: internal/adapters/driving/grpcapi/plugin_interceptor.go ; peer auth: internal/adapters/driving/pluginhost/peer_creds.go
host RPCs: internal/adapters/driving/pluginhost/host_server.go - Log, GetConfig, SetConfig, GetData ; fetch.go - Fetch (GET/HEAD, maxFetchBytes, fetchTimeout) ; fetch_lan.go - FetchLan
frame connect-src: frontend/packages/client/src/plugins/hostProtocol.ts - buildConnectSrc ; internal/adapters/driving/http/plugin_frame_handler.go - pluginFramePolicy
bridge: frontend/packages/client/src/plugins/bridgeScript.ts - EveyBridge
cosign: internal/adapters/driven/pluginrunner/cosign.go - NewCosignVerifier, readPackageKey, verifyBlobSignature ; cosign 3 vs --tlog-upload=false: release run of the project's plugin repositories (cosign-installer default) ; internal/config/config.go - CosignPolicy validation
distribution, repository links: internal/app/plugin/install_source.go - resolveInstallSource ; internal/adapters/driven/pluginrelease/github.go - Latest (one .zip, .sha256 or asset digest) ; internal/app/plugin/auto_update.go ;
install order: internal/app/plugin/install.go - installLocalZip, parseAndValidateManifest, resolveExistingPlugin, verifyPluginIntegrity, extractPluginToStaging, validateStagedPlugin, checkEscalatedWarnings, swapAndPersistPlugin ; update.go - ApplyUpdate ; zip limits: docs/SECURITY.md (ZIP extraction)
resource limits: internal/config/config.go - Plugins ; internal/adapters/driven/pluginrunner/runner_resmon.go ; i18n admin.plugins.resourceLimits.*
error texts: internal/adapters/driven/pluginrunner/manifest.go ; internal/domain/plugin/model.go ; internal/app/plugin/install.go ; cosign.go ; runner_resmon.go
-->
