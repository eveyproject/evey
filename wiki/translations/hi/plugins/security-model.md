---
source_sha: 9e6e3700e4bbac5ad4591f0c68ca8fa07624e5ecb30bfdd991f6e078d4fc4895
reviewed: true
---
# अनुमतियाँ और स्लॉट { #permissions-and-slots }

प्लगइन बनाने वालों के लिए: manifest क्या बता सकता है, इंस्टॉलर क्या जाँचता है, और
चलते समय प्लगइन पर कौन से नियम लागू होते हैं। नीचे की सूची वह है जिसमें से आप
चुनते हैं; सर्वर प्लगइन को कैसे सीमित रखता है, और यह सीमा क्या नहीं रोक सकती, यह
[प्लगइन सैंडबॉक्स और ख़तरा मॉडल](../SECURITY.md) में बताया गया है।

## इंस्टॉल के समय क्या जाँचा जाता है { #what-is-checked-at-install }

प्लगइन इंस्टॉल के समय मना हो जाता है, जब:

- उसका स्रोत न अपलोड की गई ZIP है, न कोई `https://` लिंक: सर्वर पर का रास्ता और
  सादा `http://` लिंक अस्वीकार किए जाते हैं (देखें
  [पैकेज कहाँ से आता है](../SECURITY.md#where-the-package-comes-from));
- `kind` नहीं है, या न `plugin` है न `theme`;
- `kind: plugin` में `language` या `entrypoint` नहीं है, या `kind: theme` इन्हें
  बताता है, या `permissions` या `capabilities` बताता है;
- कोई अनुमति या क्षमता अनजानी है;
- कोई फ़्रंटएंड मॉड्यूल [स्लॉट की सूची](#slot-whitelist) से बाहर का स्लॉट चुनता है;
- `external_fetch` की कोई एंट्री [fetch के नियम](#external-fetch-rules) तोड़ती है,
  या `network` बिना किसी एंट्री के बताया गया है;
- ZIP [extraction की सीमाएँ](../SECURITY.md#zip-extraction) तोड़ता है;
- स्थैतिक विश्लेषण में कोई गंभीर पैटर्न मिलता है, या कोई ऐसी चेतावनी जिसे
  इंस्टॉलर गंभीर ही मानता है (असुरक्षित deserialization, obfuscation)। compiled
  binary, अंदर रखे आर्काइव और native code मना होते हैं, जब तक manifest
  `native-binary` न बताए।

विश्लेषण से पहले comment हटा दिए जाते हैं, इसलिए comment में बंद की गई लाइन दर्ज
नहीं होती। श्रेणियों की सूची
[प्लगइन सैंडबॉक्स और ख़तरा मॉडल](../SECURITY.md#static-analysis) में है।

इंस्टॉल करने से पहले एडमिन बताई गई अनुमतियाँ और क्षमताएँ देखता है, और यह भी
कि विश्लेषण में क्या मिला; स्लॉट, होस्ट और सिग्नेचर अपडेट के समय और सुरक्षा डैशबोर्ड पर दिखते हैं। प्लगइन जो भी बताता है, उसमें से कुछ भी चुपचाप नहीं
दिया जाता।

## प्लगइन किन सीमाओं में चलता है { #what-the-plugin-runs-under }

manifest कुछ भी बताए:

- प्लगइन अपना फ़ोल्डर देखता है, सर्वर का डेटा नहीं;
- उसके पास सीधा नेटवर्क नहीं होता: `network` अनुमति वाला प्लगइन अपनी
  `external_fetch` सूची के होस्ट तक होस्ट के `Fetch` कॉल से पहुँचता है, और कहीं
  नहीं; `network.lan` के साथ वह एडमिन के नेटवर्क के उस एक सर्वर तक भी पहुँचता है
  जिसकी अनुमति एडमिन ने उसे दी है, `FetchLan` के ज़रिए;
- `subprocess` के बिना वह child process शुरू नहीं कर सकता (thread काम करते हैं);
- वह संसाधनों की उन सीमाओं में चलता है जिन्हें एडमिन बदल सकता है: डिफ़ॉल्ट रूप
  से 256 MiB मेमोरी, 64 प्रोसेस और thread, उसके फ़ोल्डर के लिए 100 MiB डिस्क, और
  कम CPU प्राथमिकता।

डेवलपमेंट के दौरान सिग्नेचर वैकल्पिक है। प्लगइन पर सिग्नेचर कैसे करें, और सर्वर
कौन सी सिग्नेचर नीति लागू कर सकता है: [प्लगइन लिखना](dev-setup.md#7-sign-your-plugin)।

## अनुमतियों की सूची { #permissions-catalog }

अनुमति `permissions` में बताई जाती है; कोई और मान इंस्टॉल मना करवा देता है।
वेबहुक पाना (`webhook.receiver`) और मेटाडेटा देना (`metadata.provider`) क्षमताएँ
हैं, जो `capabilities` में बताई जाती हैं: देखें
[प्लगइन API संदर्भ](api-reference.md#capabilities)।

| अनुमति | यह क्या देती है |
|---|---|
| `network` | बैकएंड `Fetch` कॉल कर सकता है। इसके साथ खाली न हो ऐसी `external_fetch` सूची होनी चाहिए; उसके बिना इंस्टॉल के समय मना। प्रोसेस के पास खुद फिर भी कोई socket नहीं होता। |
| `network.lan` | बैकएंड `FetchLan` कॉल कर सकता है, एडमिन के नेटवर्क के एक सर्वर की ओर, जिसकी अनुमति एडमिन इंस्टॉल के बाद देता है। manifest किसी होस्ट का नाम नहीं लेता। अनुमति के बिना हर कॉल मना होता है। देखें [LAN गंतव्य के नियम](#lan-destination-rules)। |
| `history.import` | बैकएंड `ImportWatchHistory` कॉल कर सकता है और `history.users` और `history.export` event पाता है, सिर्फ़ तब जब एडमिन इस प्लगइन के लिए कोई आयात तैयार करता या चलाता है। देखें [देखने के इतिहास का आयात](api-reference.md#watch-history-import)। |
| `subprocess` | बैकएंड child process शुरू कर सकता है। इसके बिना launcher का kernel फ़िल्टर `fork`, `vfork` और `CLONE_THREAD` के बिना `clone` को मना करता है, और interpreter वाले प्लगइन के लिए seccomp shim `execve` को मना करता है। thread दोनों हालत में काम करते हैं। एडमिन को एक अलग चेतावनी दिखती है। |
| `native-binary` | पैकेज में `.so`, `.dll`, `.exe`, `.wasm`, `.jar`, अंदर रखे आर्काइव या ऐसा native code हो सकता है जिसे विश्लेषण पढ़ नहीं सकता। एडमिन को ऐसा कोड दिखता है जिसे पढ़ा नहीं जा सकता, और उसे यह स्वीकार करना होता है। `go` प्लगइन के लिए ज़रूरी। |
| `filesystem` | प्लगइन के फ़ोल्डर के बाहर फ़ाइल सिस्टम छूने का बताया गया इरादा। दर्ज होता है और एडमिन को दिखाया जाता है; सैंडबॉक्स प्लगइन के फ़ोल्डर के बाहर कोई फ़ाइल पहुँच नहीं देता, चाहे कुछ भी बताया गया हो। |
| `media.read` | होस्ट पर `GetMediaItem` और `ListMediaItems`: मीडिया का पूरा रिकॉर्ड। |
| `media.write` | होस्ट पर `UpdateMetadata`, उस प्लगइन के लिए जो `metadata.provider` क्षमता भी घोषित करता है। |
| `api.library` | `media.read` वाले ही मीडिया पढ़ने के कॉल। |
| `api.user` | `GetUserPreferences` के लिए आरक्षित, जो आज दिया नहीं जाता। |
| `api.metadata` | `media.write` वाला ही `UpdateMetadata` कॉल, उसी क्षमता की शर्त के साथ। |
| `notification.sender` | `SendNotification` के लिए आरक्षित, जो आज दिया नहीं जाता। |
| `public` | इंटरफ़ेस मीडिया आइटम की एक सुरक्षित झलक पढ़ सकता है (id, टाइटल, टाइप, साल, सारांश, पोस्टर), कभी रास्ते या stream नहीं। देखें [`evey.media.*`](api-reference.md#eveymedia-permission-public)। |
| `media.files` | `public` जो लौटाता है उसमें हर मीडिया आइटम की फ़ाइल का रास्ता और आकार जोड़ता है। टोकन में यह सिर्फ़ तब होती है जब देखने वाला एडमिन हो; बाकी सबके लिए टोकन बनाते समय हटा दी जाती है। रास्ता सर्वर के फ़ोल्डरों के नाम बताता है, इसलिए एडमिन इसे इंस्टॉल की सहमति में देखता है। |
| `media.gaps` | इंटरफ़ेस पढ़ सकता है कि लाइब्रेरी में क्या कम है (मौजूद सीरीज़ के प्रसारित एपिसोड, शुरू की गई saga की रिलीज़ फ़िल्में), Evey का निकाला हुआ, TMDB से सहेजी जानकारी के आधार पर। प्लगइन कभी TMDB को कॉल नहीं करता। टोकन में यह सिर्फ़ तब होती है जब देखने वाला एडमिन हो। |
| `media.trash` | अपने `admin.nav` पेज पर इंटरफ़ेस Evey से मीडिया फ़ाइलों को लाइब्रेरी के ट्रैश में ले जाने को कह सकता है। यह कभी टोकन scope नहीं: होस्ट पेज Evey के रिकॉर्ड से Evey की अपनी पुष्टि दिखाता है, और वहाँ एडमिन की हाँ ही एडमिन endpoint को एडमिन के सेशन पर बुलाती है। फ़ाइलें `.evey-trash` में ले जाई जाती हैं, कभी मिटाई नहीं जातीं। |
| `prefs` | इंटरफ़ेस मौजूदा उपयोगकर्ता की पसंद प्लगइन के अपने हिस्से में पढ़ और लिख सकता है। देखें [`evey.prefs.*`](api-reference.md#eveyprefs-permission-prefs)। |
| `hardware.gpu` | प्रोसेस को होस्ट का DRM render node मिलता है (असली `renderD1xx`, कभी card node नहीं)। यह kernel driver पर हमले का एक रास्ता है, और transcoder के साथ बँटी GPU मेमोरी की एक सीमा: अटका हुआ GPU ट्रांसकोडिंग रोक सकता है। इसके बिना GPU node Landlock की अनुमति सूची से पूरी तरह बाहर रहते हैं; इसके साथ launcher उसी एक फ़ाइल तक सीमित एक `IOCTL_DEV` नियम जोड़ता है (Landlock ABI 5 या नया; पुराने kernel पर सिर्फ़ पढ़ने और लिखने की पहुँच से ही command भेजे जा सकते हैं)। प्लगइन इंस्टॉल होने के बाद सुरक्षा डैशबोर्ड एक गंभीर चेतावनी दिखाता है। यह सिर्फ़ उन प्लगइन को दें जिन्हें आप सैंडबॉक्स के बाहर भी चला लेते। |

## External fetch के नियम { #external-fetch-rules }

`external_fetch: [...]` में बताए जाते हैं और इंस्टॉल के समय जाँचे जाते हैं
(`validateExternalFetch`)। सब या कुछ नहीं: एक भी गलत एंट्री पूरा इंस्टॉल मना करवा
देती है।

एंट्री एक **होस्ट का नाम** है। आगे लगा scheme और अंत का path पार्स के समय हटा दिए
जाते हैं; सिर्फ़ होस्ट का नाम रखा जाता है। होस्ट ठीक-ठीक मिलने चाहिए और `*.example.com`
जैसा wildcard इंस्टॉल पर मना हो जाता है। बिना port वाली एंट्री सिर्फ़ port 80 और 443 की
अनुमति देती है; `host:port` सिर्फ़ उसी port की।

| एंट्री | मान्य | कारण |
|---|---|---|
| `api.tmdb.org` | हाँ | होस्ट का पूरा नाम, सामान्य रूप |
| `https://api.tmdb.org` | हाँ | scheme और path पार्स के समय हटा दिए जाते हैं, होस्ट का नाम रहता है |
| `api.example.com:8443` | हाँ | यह होस्ट, सिर्फ़ port 8443 पर |
| `*.tmdb.org` | नहीं | wildcard इंस्टॉल पर मना हो जाते हैं; हर होस्ट अलग से लिखें |
| `*` | नहीं | अकेला wildcard मना है |
| `192.168.1.1`, `::1` | नहीं | IP मना हैं, दोनों तरह के |

चलते समय होस्ट का broker अपनी सीमाएँ जोड़ता है, जिन्हें manifest बढ़ा नहीं सकता:
सिर्फ़ `http` और `https`, सिर्फ़ `GET` और `HEAD`, लक्ष्य होस्ट आपकी सूची से
बड़े-छोटे अक्षर का फ़र्क किए बिना मिलाया जाता है, लक्ष्य port एंट्री से मिलाया जाता है
(port न लिखा हो तो 80 या 443), DNS से पता निकालने के बाद निजी या आरक्षित पते मना, body 8 MiB
तक और request 20 सेकंड तक सीमित। redirect को सूची, port वाले नियम और पते वाले नियम से
फिर से जाँचा जाता है।

वही होस्ट सूची, आगे `https://` लगाकर, प्लगइन के फ़्रेम का `connect-src` बनती है:
विजेट उन होस्ट को सीधे कॉल कर सकता है, सिर्फ़ `https` पर।

## LAN गंतव्य के नियम { #lan-destination-rules }

`network.lan` प्लगइन को एडमिन के नेटवर्क के **एक** सर्वर तक पहुँचने देता है, जैसे
`192.168.1.10` पर कोई Jellyfin या Plex। manifest किसी होस्ट का नाम नहीं लेता:
इंस्टॉल के बाद एडमिन प्लगइन के कार्ड पर सर्वर का पता लिखता है, देखता है कि वह
किस पते पर हल होता है और, HTTPS पर, उसके प्रमाणपत्र की सार्वजनिक कुंजी का
फ़िंगरप्रिंट, और दोनों की पुष्टि करता है
([प्लगइन को अपने नेटवर्क के किसी सर्वर तक पहुँच दें](../plugins.md#give-a-plugin-access-to-a-server-of-your-network))।
सिर्फ़ यही पुष्टि अनुमति लिखती है; प्लगइन उसे न पढ़ सकता है, न बदल सकता है।

प्लगइन क्या देता है, और क्या कभी नहीं देखता:

- प्लगइन एक **path** देता है, `/` से शुरू होने वाला, अपनी query के साथ
  (`/Items?userId=...&limit=500`)। पूरा URL, `//` से शुरू होने वाला path, कोई
  backslash या control character मना है। सर्वर दिए गए scheme, होस्ट और port से
  URL बनाता है: ठीक वही, कोई wildcard नहीं।
- प्लगइन कभी होस्ट, पता या कुंजी नहीं देखता। एडमिन कुंजी लिखता है और चुनता है
  कि सर्वर उसे कैसे जोड़े: हेडर या क्वेरी पैरामीटर, उसके चुने नाम से। प्लगइन का
  भेजा उसी नाम का हेडर या क्वेरी पैरामीटर पहले हटा दिया जाता है। प्लगइन को लौटाए
  गए error संदेशों में कोई URL नहीं होता, और कुंजी जवाब के हेडर से (query दोहराने
  वाला `Location`) और, जब वह 8 अक्षर या उससे लंबी हो, body से काट दी जाती है।
- कुंजी डेटाबेस में एन्क्रिप्ट करके रखी जाती है (देखें
  [स्टोर किए गए गुप्त मान एन्क्रिप्टेड](../backups.md#secrets-encrypted-at-rest)) और
  सिर्फ़ उसी request के लिए डिक्रिप्ट होती है जिसमें वह जोड़ी जाती है। मास्टर कुंजी
  की फ़ाइल डेटा फ़ोल्डर के `keys` फ़ोल्डर में रहती है, जिसे कोई भी प्लगइन sandbox
  पढ़ नहीं सकता।
- `X-Forwarded-*`, `Forwarded`, `X-Real-IP`, `Via` और वह हेडर जिससे सर्वर क्लाइंट
  का पता पढ़ता है, प्लगइन के हेडर से हटा दिए जाते हैं, `FetchLan` और `Fetch`
  दोनों पर।

हर request पर सर्वर क्या लागू करता है:

- सिर्फ़ `GET` और `HEAD`; body 8 MiB तक सीमित (`truncated` यह बताता है), request
  20 सेकंड तक, हेडर 8 KiB तक, और एक प्लगइन के ज़्यादा से ज़्यादा 4 request एक साथ
  चल सकते हैं, `Fetch` और `FetchLan` मिलाकर।
- 3xx प्लगइन को जैसा है वैसा लौटाया जाता है, कभी फ़ॉलो नहीं किया जाता।
- सर्वर उसी पते से जुड़ता है जिसकी एडमिन ने पुष्टि की, और किसी और से नहीं।
  जुड़ने से पहले नाम फिर से हल किया जाता है: जब वह पुष्टि किए गए पते की ओर इशारा
  नहीं करता, तो request तब तक मना होता है जब तक एडमिन नए पते की पुष्टि नहीं
  करता। एक हिस्से वाला नाम जिसका जवाब Docker का अपना DNS देता है (container का
  नाम, जैसे `jellyfin`) अपवाद है: वह हर कनेक्शन पर हल किया जाता है, port तय रहता
  है। loopback, link-local, unspecified और multicast पते, और सर्वर के अपने पते, हर
  हाल में मना हैं।
- HTTPS पर, सर्वर के प्रमाणपत्र में वही सार्वजनिक कुंजी होनी चाहिए जिसके SHA-256
  फ़िंगरप्रिंट की एडमिन ने पुष्टि की। उसकी chain और उसका नाम नहीं जाँचे जाते: घरेलू
  नेटवर्क के सर्वर के पास self-signed प्रमाणपत्र होता है, या किसी दूसरे नाम का
  (Plex: `*.plex.direct`), इसलिए pin की गई कुंजी ही जाँच है। इसे बंद नहीं किया
  जा सकता।
- सादा HTTP स्वीकार है: एडमिन को चेतावनी दी जाती है कि कुंजी और डेटा बिना
  एन्क्रिप्शन के जाते हैं।

जब कोई अपडेट प्लगइन की कोई अनुमति जोड़ता या हटाता है, तो अनुमति मिटा दी जाती है,
और एडमिन उसे फिर से देता है। डेमो इंस्टेंस पर `FetchLan` हमेशा मना होता है।

| स्थिति | कोड |
|---|---|
| कोई गंतव्य नहीं दिया गया, या अनुमति रद्द कर दी गई | `FAILED_PRECONDITION` |
| नाम अब उस पते पर हल नहीं होता जिसकी एडमिन ने पुष्टि की | `FAILED_PRECONDITION` |
| सर्वर के प्रमाणपत्र में अब pin की गई कुंजी नहीं है | `FAILED_PRECONDITION` |
| प्लगइन अक्षम है, इंस्टेंस डेमो है, या पता उनमें से है जो हमेशा अस्वीकार किए जाते हैं | `PERMISSION_DENIED` |
| ऐसा path जो path नहीं है, `GET` या `HEAD` के अलावा कोई method, 8 KiB से ज़्यादा हेडर | `INVALID_ARGUMENT` |
| प्लगइन के 4 request पहले से चल रहे हैं | `RESOURCE_EXHAUSTED` |
| request को 20 सेकंड से ज़्यादा लगे | `DEADLINE_EXCEEDED` |
| सर्वर तक पहुँचा नहीं जा सकता | `UNAVAILABLE` |

## स्लॉट की अनुमति सूची { #slot-whitelist }

प्लगइन इंटरफ़ेस सिर्फ़ उन स्लॉट में डाल सकते हैं जिनकी साफ़ अनुमति है। संवेदनशील
रास्ते जानबूझकर इसमें नहीं हैं।

| स्लॉट | साइन-इन ज़रूरी | टिप्पणी |
|---|---|---|
| `home.section` | हाँ | मुख्य पेज का कंटेंट वाला हिस्सा |
| `home.hero` | हाँ | सबसे ऊपर वाला बड़ा बैनर |
| `library.sidebar` | हाँ | लाइब्रेरी पेज का साइडबार |
| `media.detail.sidebar` | हाँ | मीडिया के जानकारी वाले पेज का साइडबार |
| `player.overlay` | हाँ | प्लेयर के ऊपर की परत |
| `settings.user.appearance` | हाँ | उपयोगकर्ता सेटिंग्स में रूप-रंग वाला हिस्सा |
| `sidebar.bottom` | हाँ | नेविगेशन साइडबार का निचला हिस्सा |
| `admin.nav` | हाँ | एडमिन पैनल में एक मेन्यू एंट्री, जो प्लगइन का अपना सैंडबॉक्स वाला पेज खोलती है; यह मौजूदा एडमिन स्क्रीन में कुछ नहीं डालती |
| `admin.plugin.config` | हाँ | प्लगइन का अपना config पैनल, बने-बनाए फ़ॉर्म की जगह, एडमिन की प्लगइन स्क्रीन पर उसके अपने कार्ड में |

**कभी अनुमति नहीं:** `admin.*` (`admin.nav` और `admin.plugin.config` को छोड़कर), `login.*`, `setup.*`,
`profile.security.*`। ये रास्ते साइन-इन या अधिकारों के लिए अहम हैं, और वहाँ कुछ
डालना अधिकार बढ़ाने या phishing का रास्ता है।

`admin.nav` का कंटेंट भी बाकी स्लॉट की तरह सैंडबॉक्स में है: यह
`allow-same-origin` के बिना एक `<iframe sandbox="allow-scripts">` में बनता है, ऐसे
पेज में जिसकी नीति `default-src 'none'` है, इसलिए यह एडमिन वाले हिस्से में दिखाया
गया किसी तीसरे पक्ष का कंटेंट है, प्लगइन को दिया गया कोई एडमिन अधिकार नहीं। यही `admin.plugin.config` पर भी लागू
होता है, बस वहाँ एक और bridge कॉल है: `evey.config.save` सिर्फ़ इसी प्लगइन का अपना
config लिखता है, और कुछ नहीं, एडमिन के सेशन पर और schema के विरुद्ध जाँचकर, जैसे बना-बनाया
फ़ॉर्म। होस्ट इसका जवाब सिर्फ़ उसी स्लॉट में देता है।

bridge सीमित करता है कि फ़्रेम पेज से क्या माँग सकता है: `evey.toast` एक सेकंड में
ज़्यादा से ज़्यादा 3 संदेश, 200 अक्षर, कोई HTML नहीं; `evey.navigate` सिर्फ़
`/home`, `/library`, `/media`, `/player`, `/settings` और `/search`;
`evey.openExternal` सिर्फ़ `themoviedb.org` और `imdb.com` के https पेज, नए टैब
में, फ़्रेम में क्लिक के बाद (सिर्फ़ वेब); `evey.resize` 50-800 px के बीच। फ़्रेम के पास कोई token नहीं होता: `public` और `prefs` कॉल के
लिए होस्ट (प्लगइन, उपयोगकर्ता) तक सीमित पाँच मिनट का एक token बनाता है, और सर्वर
डिफ़ॉल्ट रूप से हर वह method मना करता है जिसका नाम उस token में नहीं है।

## अपडेट का तरीका { #update-workflow }

1. एडमिन एक नया ZIP अपलोड करता है। `PreviewPluginUpdate` स्थैतिक विश्लेषण और
   सिग्नेचर की जाँच चलाता है, और इंस्टॉल किए गए वर्ज़न से अनुमतियों, क्षमताओं,
   स्लॉट और `external_fetch` का फ़र्क लौटाता है।
2. अगर फ़र्क खाली नहीं है, तो अपडेट लागू होने से पहले एडमिन को उसे स्वीकार करना
   होता है (`requires_ack = true`; अपलोड route से, `accept_permission_changes=true`)।
3. पैकेज का hash पूर्वावलोकन के समय लिया जाता है और लागू करते समय जाँचा जाता है:
   जिस ZIP का विश्लेषण हुआ, वही इंस्टॉल होता है।
4. जब फ़र्क कोई अनुमति जोड़ता या हटाता है, तो प्लगइन का
   [LAN गंतव्य](#lan-destination-rules), अगर हो, लागू करते समय रद्द कर दिया जाता है:
   एडमिन उसे फिर से देता है।
5. साइनिंग कुंजी की निरंतरता जाँची जाती है: इंस्टॉल किए गए वर्ज़न से अलग कुंजी
   से साइन किया हुआ, या अब साइन न किया हुआ अपडेट तब तक मना रहता है जब तक एडमिन
   नया प्रकाशक स्वीकार नहीं करता। `EVEY_PLUGINS_COSIGN_POLICY=enforce` में, लागू
   करने वाले कदम पर भरोसे से बाहर या अमान्य सिग्नेचर अपडेट रोक देता है, भले ही
   पूर्वावलोकन पास हो गया हो।

## अपने-आप अपडेट { #automatic-updates }

कोई प्लगइन उस रिपॉज़िटरी को फ़ॉलो कर सकता है जिससे वह इंस्टॉल हुआ था
(`https://github.com/<owner>/<repo>`)। हर घंटे सर्वर GitHub API से सबसे नई
release पढ़ता है, उसका zip एक बार डाउनलोड करता है, उन्हीं बाइट्स को परखता है
और उन्हीं बाइट्स को ऊपर बताई गई पूरी इंस्टॉल प्रक्रिया से इंस्टॉल करता है।

- **अस्वीकार** जब स्टैटिक विश्लेषण कोड को अस्वीकार करता है: कोई गंभीर खोज,
  या ऐसी चेतावनी जिसे इंस्टॉल खुद रोकता है (`deserialization`,
  `obfuscation`, `native-binary` के बिना `native_code`)। एडमिन को सूचना दी
  जाती है; कुछ भी इंस्टॉल नहीं होता।
- **एडमिन के लिए रोकी गई** जब release ऐसी अनुमति, क्षमता, स्लॉट या
  `external_fetch` होस्ट माँगती है जो इंस्टॉल किए गए वर्ज़न में नहीं है,
  विश्लेषण की ऐसी तरह की चेतावनी लाती है जो इंस्टॉल किए गए वर्ज़न में नहीं
  थी, `kind` (थीम और प्लगइन) या `language` बदलती है, pre-release है, किसी दूसरी कुंजी से साइन है या अब साइन नहीं है, या जब इंस्टॉल किया
  गया वर्ज़न साइन ही नहीं है, या जब एडमिन ने अपने-आप अपडेट बंद कर दिए हैं।
  एडमिन को हर release के लिए एक बार सूचना दी जाती है।
- **लागू** बाकी सभी मामलों में। वर्ज़न ऊँचा होना चाहिए, zip को release में
  प्रकाशित sha256 से मेल खाना चाहिए, release वही प्लगइन होनी चाहिए (वही
  `name`), और zip रिपॉज़िटरी की अपनी release फ़ाइलों से आना चाहिए।

साइनिंग ही इसे सुरक्षित बनाती है: विश्लेषण जाने-पहचाने पैटर्न पकड़ता है, हर
ख़तरनाक कोड नहीं, इसलिए जो release अपने-आप इंस्टॉल होती है उसे उस कुंजी से
साइन होना चाहिए जो प्लगइन इंस्टॉल होते समय दर्ज की गई थी। जो इस कुंजी के
बिना रिपॉज़िटरी पर कब्ज़ा करता है, उसे रोकी गई release मिलती है, इंस्टॉल की
गई नहीं।

इस नियम के आसपास तीन और सुरक्षा उपाय हैं:

- रिपॉज़िटरी को उसकी स्थायी GitHub id से फ़ॉलो किया जाता है, नाम से नहीं: नाम
  बदलने या मिटाए जाने के बाद दोबारा लिया गया नाम किसी प्लगइन से नहीं जुड़ता।
- इंस्टॉल सिर्फ़ उसी प्लगइन पर होता है जैसा उसे परखा गया था। अगर release परखे
  जाते समय कोई एडमिन उसे अनइंस्टॉल या अपडेट करता है, या उसकी कुंजी, फ़ॉलो की
  जाने वाली रिपॉज़िटरी या स्विच बदलता है, तो कुछ इंस्टॉल नहीं होता।
- रिपॉज़िटरी लिंक से इंस्टॉल उन्हीं बाइट्स से बँधा होता है जो प्रीव्यू में दिखे
  थे: प्रीव्यू release के zip का लिंक उसके sha256 के साथ लौटाता है, और इंस्टॉल
  को वही भेजा जाता है।

<!-- sources
manifest validation: internal/adapters/driven/pluginrunner/manifest.go - validateManifest, validateExternalFetch ; internal/domain/plugin/model.go - Validate ; capabilities.go - KnownPermissions, KnownCapabilities
escalated warnings, native-binary: internal/app/plugin/install.go - checkEscalatedWarnings, validateStagedPlugin
comments stripped before analysis: docs/SECURITY.md (Static analysis) ; internal/adapters/driven/pluginrunner/analyzer_normalize.go
subprocess, deny-fork, deny-inet, render-dev: cmd/evey-plugin-launcher/main.go ; i18n admin.plugins.subprocessWarning
resource defaults: internal/config/config.go - Plugins
permission per RPC: internal/adapters/driving/grpcapi/plugin_interceptor.go ; served or not: internal/adapters/driving/pluginhost/host_server.go
broker: internal/adapters/driving/pluginhost/fetch.go - Fetch, hostAllowed, maxFetchBytes, fetchTimeout
LAN destination: internal/adapters/driving/pluginhost/fetch_lan.go - FetchLan ; internal/pkg/ssrf/lan.go ; internal/domain/plugin/lan_destination.go ; internal/adapters/driven/postgres/migrations/000206_plugin_lan_destination_history_import.up.sql
frame connect-src: frontend/packages/client/src/plugins/hostProtocol.ts - buildConnectSrc ; internal/adapters/driving/http/plugin_frame_handler.go - pluginFramePolicy
slots: internal/domain/plugin/slots.go - AllowedSlots
bridge limits: frontend/packages/client/src/plugins/hostProtocol.ts ; token: internal/app/plugin/token_service.go - PluginTokenTTL ; docs/adr/0012-plugin-token-deny-by-default.md
update workflow: internal/app/plugin/update.go - ApplyUpdate ; internal/app/plugin/install.go - resolveExistingPlugin ; proto/evey/v1/admin_plugin.proto - PreviewPluginUpdate, ApplyPluginUpdate
automatic updates: internal/app/plugin/auto_update.go - updateFromRelease, newWarningCategories, checkUpdateExpectation ; update.go - KindChange, LanguageChange ; preview.go - ResolvedSource ; install.go - blockingWarning ; internal/adapters/driven/pluginrelease/github.go - Latest (asset prefix check) ; internal/domain/plugin/update.go - NormalizeRepoURL
-->
