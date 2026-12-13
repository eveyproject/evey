---
source_sha: 015cd88cb1a2b2a5bce86a22f2d950efae910aeae7c758abc7c354d976e0f82a
reviewed: true
---
# उपयोगकर्ता, प्रोफ़ाइल और अभिभावक नियंत्रण { #users-profiles-and-parental-control }

इस पेज पर दो शब्द ज़रूरी हैं:

- **खाता** वह है जिससे साइन इन होता है: एक उपयोगकर्ता नाम और एक पासवर्ड।
- **प्रोफ़ाइल** वह व्यक्ति है जो देखता है। हर प्रोफ़ाइल का अपना इतिहास, जहाँ
  छोड़ा था वहाँ से शुरू करने की जगह, पसंदीदा, भाषाएँ और होम पेज होता है।

एक खाते में कई प्रोफ़ाइल हो सकती हैं। ज़्यादातर घरों में एक ही खाता साझा
होता है, और हर व्यक्ति की एक प्रोफ़ाइल। आप हर बड़े व्यक्ति को उसका अपना खाता
भी दे सकते हैं।

यह पेज आम कामों से शुरू होता है: किसी को जोड़ना, किसी बच्चे को जोड़ना।
बारीक नियंत्रण (हर खाते की सीमाएँ, उपयोग का समय, अनुरोध, होम पेज, डाउनलोड
लिंक) उसके बाद आते हैं।

## खाते और प्रोफ़ाइल { #accounts-and-profiles }

खाते में एक उपयोगकर्ता नाम और एक पासवर्ड होता है, या वह सिंगल साइन-ऑन से
साइन इन करता है (देखें [OIDC](../oidc.md))। खाता या तो एडमिन होता है या
सामान्य। हर नया खाता एक प्रोफ़ाइल के साथ शुरू होता है, जिसका नाम उसके
उपयोगकर्ता नाम पर होता है।

## खाता बनाएँ { #create-an-account }

<figure class="evey-shot" markdown="span">
  ![डेमो सर्वर पर एडमिन → उपयोगकर्ता](../images/admin-users.webp){ loading=lazy }
  <figcaption><strong>एडमिन → उपयोगकर्ता</strong>: हर खाता, उसकी प्रोफ़ाइल, उसकी भूमिका और उसकी स्थिति के साथ (स्क्रीन अंग्रेज़ी में)।</figcaption>
</figure>

**एडमिन → उपयोगकर्ता** पर जाएँ। इसके दो तरीके हैं।

**आमंत्रण लिंक भेजें**, ताकि वह व्यक्ति अपना पासवर्ड खुद चुने:

1. **आमंत्रण लिंक बनाएं** दबाएँ।
2. चाहें तो उसे सीमित करें: **समाप्ति तिथि (वैकल्पिक)**, **अधिकतम उपयोग
   (खाली = असीमित)**, **सुलभ लाइब्रेरी** (वे लाइब्रेरी जो नए खाते को
   दिखेंगी), और वह कितनी प्रोफ़ाइल बना सकता है। **व्यवस्थापक के रूप में
   बनाएँ** पर टिक सिर्फ़ उसके लिए लगाएँ जो आपके साथ सर्वर संभालेगा।
3. **आमंत्रण लिंक** में **लिंक कॉपी करें** दबाएँ और लिंक भेज दें।

लिंक आपके ब्राउज़र के पते से बनता है। एडमिन पैनल उसी पते से खोलें जिसे बाकी
लोग इस्तेमाल करेंगे (जैसे `http://192.168.1.20:9091`), `localhost` से नहीं।
**रद्द करें** से लिंक काम करना बंद कर देता है।

**या खाता खुद बनाएँ**: **उपयोगकर्ता बनाएं** दबाएँ, **उपयोगकर्ता नाम** और
**पासवर्ड** चुनें, और उस व्यक्ति को दे दें। एडमिन के लिए **एडमिन** पर टिक
लगाएँ। आप लाइब्रेरी, प्रोफ़ाइल की संख्या और डिवाइस की संख्या भी तुरंत सेट कर
सकते हैं (देखें
[एडमिन हर खाते पर क्या रोक लगा सकता है](#what-an-administrator-can-restrict-per-account))।

खाते की लाइन पर:

- **अक्षम करें** उसका साइन इन रोक देता है, कुछ भी मिटाए बिना। **सक्षम
  करें** उसका साइन इन फिर से चालू करता है।
- **मिटाएं** खाते और उसकी प्रोफ़ाइल को हटा देता है।

## प्रोफ़ाइल, बच्चों की प्रोफ़ाइल और PIN { #profiles-kids-profiles-and-the-pin }

**प्रोफ़ाइल जोड़ने के लिए**: उस खाते से **सेटिंग्स → प्रोफ़ाइल → प्रोफ़ाइल
बनाएँ** पर जाएँ। एडमिन किसी भी खाते में **उपयोगकर्ता संपादित करें → नई
प्रोफ़ाइल** से भी प्रोफ़ाइल जोड़ सकता है। प्रोफ़ाइल में एक **नाम**, एक
**भाषा** और एक **क्षेत्र** होता है।

**बच्चे की प्रोफ़ाइल जोड़ने के लिए**:

1. प्रोफ़ाइल बनाएँ और **बच्चों की प्रोफ़ाइल** पर टिक लगाएँ।
2. एक **अधिकतम आयु रेटिंग** चुनें। अगर आप **डिफ़ॉल्ट (12+)** छोड़ देते हैं,
   तो सीमा 12 है।
3. खाते की बाकी हर प्रोफ़ाइल को एक **PIN (4 अंक)** दें। जैसे ही कोई बच्चों
   की प्रोफ़ाइल बनती है, सर्वर इसे ज़रूरी कर देता है, और बिना PIN वाली
   प्रोफ़ाइल सेव नहीं करता।

फिर बच्चे को क्या दिखता है:

- बच्चों की प्रोफ़ाइल बिना PIN के खुलती है।
- उससे निकलकर दूसरी प्रोफ़ाइल में जाने पर उस प्रोफ़ाइल का PIN माँगा जाता है।
- उम्र की सीमा से ऊपर के टाइटल कभी नहीं दिखते (देखें
  [उम्र की सीमा](#age-limits))।

??? info "PIN की बारीकियाँ, और प्रोफ़ाइल कौन संभाल सकता है"

    - पहली बार PIN सेट करने पर खाते का पासवर्ड माँगा जाता है। उसे बदलने पर
      मौजूदा PIN माँगा जाता है। **सेटिंग्स → अभिभावक नियंत्रण** उस प्रोफ़ाइल
      का PIN सेट करता है जो अभी इस्तेमाल हो रही है।
    - प्रोफ़ाइल और अभिभावक सेटिंग्स सिर्फ़ ऐसी प्रोफ़ाइल से संभाली जा सकती
      हैं जो बच्चों की प्रोफ़ाइल नहीं है।
    - गलत PIN प्रोफ़ाइल को कुछ देर के लिए लॉक कर देते हैं, और अंदाज़ा लगाना जारी
      रहे तो हर बार ज़्यादा देर के लिए। बच्चों की प्रोफ़ाइल की लॉक स्क्रीन पर डाला
      गया अभिभावक PIN उन वयस्क प्रोफ़ाइलों की गलत कोशिशों में गिना जाता है जिन पर उसे आज़माया
      गया। लॉक जल्दी हटाने के लिए, एडमिन, या खाते के पासवर्ड के साथ खाते का मालिक,
      `POST /api/v1/profiles/{id}/parental/reset-lockout` कॉल करता है (मालिक के
      लिए body `{"currentPassword": "..."}`)। बच्चों की प्रोफ़ाइल से यह मना है।
    - एडमिन के खाते में बच्चों की प्रोफ़ाइल नहीं हो सकती: उसकी सीमा एडमिन की
      अपनी लाइब्रेरी का कुछ हिस्सा छिपा देती।

## उम्र की सीमा { #age-limits }

उम्र की सीमा सर्वर लागू करता है, ऐप नहीं। सीमा से ऊपर का टाइटल सिर्फ़ स्क्रीन
पर छिपाया नहीं जाता: वह बच्चों की प्रोफ़ाइल को कभी भेजा ही नहीं जाता। यह
ब्राउज़ करने, खोजने, चलाने और डाउनलोड, सब पर लागू होता है।

- **कौन सी रेटिंग इस्तेमाल होती है।** उम्र प्रोफ़ाइल के **क्षेत्र** की रेटिंग
  व्यवस्था से पढ़ी जाती है (**सेटिंग्स → प्रोफ़ाइल → संपादित करें**)।
  **स्वचालित** चुनने पर क्षेत्र प्रोफ़ाइल की भाषा से तय होता है, और जब उससे
  क्षेत्र तय न हो सके तो ब्रिटिश व्यवस्था इस्तेमाल होती है।
- **जिस टाइटल की रेटिंग इस्तेमाल नहीं की जा सकती**, वह बच्चों की प्रोफ़ाइल से छिपा दिया
  जाता है, दिखाया नहीं जाता।
- **शक हो तो ना।** अगर सर्वर किसी प्रोफ़ाइल की सेटिंग्स नहीं पढ़ पाता (जैसे
  डेटाबेस की कोई गड़बड़ी), तो वह सामग्री को मंज़ूरी देने की जगह मना कर देता
  है।
- **डाउनलोड पर भी।** फ़ोन पर डाउनलोड की गई फ़िल्म ऑफ़लाइन भी अपनी सीमा
  रखती है: अगर किसी दूसरी प्रोफ़ाइल का डाउनलोड बच्चों की प्रोफ़ाइल की उम्र
  की सीमा से ऊपर है, तो वह उसे नहीं खोल सकती।

एडमिन पर प्रोफ़ाइल की सीमाएँ लागू नहीं होतीं।

## एडमिन हर खाते पर क्या रोक लगा सकता है { #what-an-administrator-can-restrict-per-account }

ये सेटिंग्स **उपयोगकर्ता बनाएं** और **उपयोगकर्ता संपादित करें** में हैं, और
**एडमिन → उपयोगकर्ता** में खाते की लाइन पर भी।

| सेटिंग | यह क्या करती है |
| --- | --- |
| **लाइब्रेरी एक्सेस** (लाइन पर **लाइब्रेरी** बटन) | वे लाइब्रेरी जो खाते को दिखती हैं। बाकी उसे कहीं नहीं दिखतीं: न खोज में, न उसके होम पेज पर। एडमिन को हमेशा सब कुछ दिखता है। |
| **अधिकतम बिटरेट** (**बिटरेट** बटन) | खाते को मिलने वाली वीडियो क्वालिटी को छह प्रीसेट में से एक, 1 से 40 Mbps तक, या असीमित, पर सीमित करता है। इससे ऊपर का टाइटल बदलकर इसी सीमा तक लाया जाता है। |
| **अधिकतम प्रोफ़ाइल** | खाता कितनी प्रोफ़ाइल बना सकता है (0 = कोई सीमा नहीं)। |
| **प्रति प्रोफ़ाइल अधिकतम डिवाइस** | हर प्रोफ़ाइल अपने सभी डिवाइस पर मिलाकर एक साथ कितने वीडियो चला सकती है (0 = कोई सीमा नहीं)। इससे एक ज़्यादा वीडियो शुरू होते ही मना कर दिया जाता है। |

**इस रूप में जुड़ें** सर्वर को ठीक वैसे दिखाता है जैसे वह उपयोगकर्ता उसे
देखता है। किसी रोक को जाँचने या कोई समस्या खुद देखने के लिए इसका इस्तेमाल
करें। स्क्रीन पर एक पट्टी बनी रहती है, और **बाहर निकलें** आपको आपके अपने
खाते में वापस ले जाता है।

## उपयोग का समय { #opening-hours }

आप बच्चों की प्रोफ़ाइल को सिर्फ़ कुछ तय घंटों में देखने दे सकते हैं।

1. **सेटिंग्स → प्रोफ़ाइल** में बच्चों की प्रोफ़ाइल के पास घड़ी वाला आइकन
   दबाएँ।
2. **उपयोग समय तक सीमित करें** चालू करें। Evey सुझाता है: सोमवार से शुक्रवार
   18:00 से 22:00, और शनिवार और रविवार 9:00 से 12:00 और 14:00 से 21:00।
3. समय को अपने हिसाब से बदलें, या तो **कार्यदिवस / सप्ताहांत** से (सोमवार से
   शुक्रवार का एक हिस्सा, सप्ताहांत का एक), या **दिन-ब-दिन** से।

एक दिन में कई समय-खंड हो सकते हैं। कोई खंड आधी रात के पार जा सकता है (20:00
से 0:30)। जिस दिन कोई खंड नहीं है, वह दिन बंद रहता है।

क्या होता है:

- **तय घंटों के बाहर**, प्रोफ़ाइल हर जगह बंद रहती है: ब्राउज़ करना, फ़िल्में,
  संगीत, डाउनलोड। हर ऐप एक लॉक स्क्रीन दिखाता है जिस पर लिखा होता है कि यह
  फिर कब खुलेगी।
- **बंद होने से दस मिनट पहले**, प्लेयर एक चेतावनी दिखाता है। बंद होने के
  समय प्लेबैक रुक जाता है।
- **फिर भी बच्चे को प्रोफ़ाइल खोलने देने के लिए**, लॉक स्क्रीन पर **अभिभावक PIN**
  टाइप करें: उसी खाते की किसी ऐसी प्रोफ़ाइल का PIN जो बच्चों की प्रोफ़ाइल
  नहीं है। इससे बच्चों की प्रोफ़ाइल उसके अगले खुलने के समय तक खुल जाती है।
  बच्चे का अपना PIN यहाँ काम नहीं करता। **प्रोफ़ाइल बदलें** प्रोफ़ाइल की
  सूची पर वापस ले जाता है।

??? info "समय क्षेत्र और खास स्थितियाँ"

    - सर्वर ये घंटे अपने समय क्षेत्र में लागू करता है: **एडमिन → सर्वर
      कॉन्फ़िग → भाषा और क्षेत्र → सर्वर का समय क्षेत्र** (खाली हो तो `TZ`
      वेरिएबल, फिर Europe/Paris)। टैबलेट की घड़ी बदलने से कुछ नहीं बदलता।
    - जब किसी हिस्से के दिनों के समय अलग-अलग हों, तो **दिन-ब-दिन** से वापस
      **कार्यदिवस / सप्ताहांत** पर जाने से मना कर दिया जाता है, ताकि गलती से
      कुछ खो न जाए।
    - जिस समय-सारिणी को सर्वर पढ़ नहीं पाता, उसमें प्रोफ़ाइल बंद ही रहती है।
    - बिना कनेक्शन के चलाई गई डाउनलोड की हुई फ़िल्म कभी सर्वर तक नहीं
      पहुँचती, इसलिए उस पर ये घंटे लागू नहीं होते।

## अनुरोध { #requests }

लोग ऐसी फ़िल्म, सीरीज़ या कलाकार माँग सकते हैं जो अभी आपके पास नहीं है। उनके
अनुरोध **एडमिन → मीडिया अनुरोध** में आते हैं। हर अनुरोध के लिए **स्वीकृत
करें**, **अस्वीकार करें** या **बाद में** चुनें, और चाहें तो एक नोट जोड़ें।
उस व्यक्ति को आपके जवाब की सूचना मिलती है।

कौन माँग सकता है, यह तय करने के लिए **एक्सेस** टैब खोलें: **सभी
उपयोगकर्ताओं के लिए डिफ़ॉल्ट रूप से अनुरोधों की अनुमति दें**, फिर अपवादों के
लिए **प्रति-उपयोगकर्ता ओवरराइड**।

**स्वीकृत अनुरोध किसी टूल को सौंपें।** **प्लगइन** टैब उस प्लगइन को चुनता
है जो स्वीकृत अनुरोध लेता है, **स्वीकृत अनुरोध संभालने वाला प्लगइन** में
(डिफ़ॉल्ट रूप से **कोई नहीं**)। वह सिर्फ़ वे इंस्टॉल किए गए प्लगइन दिखाता है
जो ऐसा कर सकते हैं, यानी `request.fulfiller` क्षमता वाले, जैसे Radarr, Sonarr या
Lidarr के लिए कोई प्लगइन
([प्लगइन को क्या मिलता है और वह क्या कॉल कर सकता है](../plugins.md#hand-approved-requests-to-a-plugin))।
तब से आपका स्वीकृत हर फ़िल्म, सीरीज़ या संगीत अनुरोध उसे सौंपा जाता है; लंबित,
अस्वीकृत या टाला गया कभी नहीं। आपके चुनने से पहले स्वीकृत अनुरोध अपने आप
नहीं भेजा जाता: उस अनुरोध पर **प्लगइन को भेजें** उसे सौंप देता है।

हर सौंपा गया अनुरोध कतार में प्लगइन का जवाब (**स्वीकार किया गया**, टूल में
उसके संदर्भ के साथ, या **अस्वीकृत**, कारण के साथ) और तब से उसकी रिपोर्ट
दिखाता है। जब प्लगइन ने जवाब नहीं दिया, या इंतज़ार के दौरान सर्वर रुक गया,
तो अनुरोध **अनिश्चित** दिखता है: हो सकता है वह टूल तक पहुँच गया हो, और Evey
उसे अपने आप दोबारा नहीं भेजता, क्योंकि इससे शीर्षक दो बार जुड़ सकता है। आप
तय करते हैं: **दोबारा भेजें**, या जब टूल में शीर्षक दिखे तो **प्राप्त के रूप
में चिह्नित करें**। **अस्वीकृत**, **नहीं भेजा गया**, और वह अनुरोध जिसे प्लगइन अपने टूल में
**विफल** बताता है, इन पर भी **दोबारा भेजें** मिलता है: प्लगइन उसे नए सौंपने
के रूप में पाता है, और पिछले वाले पर उसकी आगे की रिपोर्ट अस्वीकार की जाती है।

अनुरोध करने वाला व्यक्ति अपने अनुरोध पर प्रगति देखता है: **कतार में**,
**खोज जारी**, प्रतिशत के साथ **डाउनलोड हो रहा है**, **आयात हुआ, अगले स्कैन
पर उपलब्ध** या **विफल**, प्लगइन के संदेश के साथ, सादे टेक्स्ट के रूप में।
अनुरोध तभी **उपलब्ध** होता है जब लाइब्रेरी स्कैन शीर्षक ढूँढ ले, प्लगइन ने
जो भी बताया हो। डेमो इंस्टेंस पर **प्लगइन** टैब लॉक रहता है।

## होम पेज { #the-home-page }

होम पेज कई लाइनों से बना है, एक के नीचे एक। जिस लाइन में दिखाने को कुछ नहीं
है, वह छिप जाती है।

| लाइन | यह क्या दिखाती है |
| --- | --- |
| **प्लेबैक फिर से शुरू करें** | जो प्रोफ़ाइल ने शुरू किया और पूरा नहीं किया, और जो सीरीज़ वह देख रही है उनमें से हर एक का अगला देखने वाला एपिसोड: हर सीरीज़ का एक कार्ड, सबसे हाल की गतिविधि पहले। कोई टाइटल 3 मिनट चलने के बाद ही इस पंक्ति में आता है, इसलिए रैंडम चुना गया या पल भर देखा गया टाइटल नहीं आता। 90 % देख लेने पर टाइटल देखा हुआ माना जाता है। |
| **संग्रह** | संग्रह, पूरी सूची के लिंक के साथ। |
| **आपके लिए अनुशंसित** | उन शैलियों की फ़िल्में और सीरीज़ जो प्रोफ़ाइल सबसे ज़्यादा देखती है: सबसे अच्छा मेल पहले, फिर रेटिंग के हिसाब से। कोई शैली तब गिनी जाती है जब वह प्रोफ़ाइल के आखिरी 200 प्लेबैक में से कम से कम 3 में आई हो। |
| **सबसे लोकप्रिय** | पिछले 90 दिनों में सर्वर पर सबसे ज़्यादा चलाई गई फ़िल्में और सीरीज़। |
| हर लाइब्रेरी की एक लाइन | उस लाइब्रेरी में सबसे नई जोड़ी गई चीज़ें, सबसे नई पहले। |

**आपके लिए अनुशंसित** और **सबसे लोकप्रिय** में वह नहीं आता जो प्रोफ़ाइल पूरा
देख चुकी है। सीरीज़ तब पूरी मानी जाती है जब उसका हर एपिसोड देख लिया गया हो।
प्लगइन अपनी लाइनें जोड़ सकते हैं।

**लाइनें कौन तय करता है:**

- हर प्रोफ़ाइल का डिफ़ॉल्ट आप **एडमिन → सर्वर कॉन्फ़िग → होम फ़ीड** में तय
  करते हैं: कौन सी लाइनें दिखें, किस क्रम में, और हर लाइन में कितने आइटम।
- फिर हर प्रोफ़ाइल **कस्टमाइज़** से अपना होम पेज व्यवस्थित कर सकती है (वेब और फ़ोन ऐप में
  होम पेज पर, TV ऐप में ऊपर की पट्टी में): कोई लाइन दिखाना या छिपाना, उसे
  ऊपर-नीचे करना, या **डिफ़ॉल्ट रीसेट करें**। यह सर्वर पर सेव होता है और
  उस प्रोफ़ाइल के लिए हर डिवाइस पर लागू होता है।
- आपकी छिपाई हुई लाइन को कोई प्रोफ़ाइल दिखा सकती है, सिवाय प्लगइन की लाइन
  के: वहाँ आपका फ़ैसला आखिरी है।

## सार्वजनिक डाउनलोड लिंक { #public-download-links }

किसी फ़िल्म या एपिसोड के पेज पर एडमिन एक **सार्वजनिक डाउनलोड लिंक** बना सकता
है (वेब और Android ऐप में)। जिसके पास भी यह लिंक है, वह बिना खाते के मूल
फ़ाइल डाउनलोड कर सकता है। लिंक आपके लिए कॉपी हो जाता है, ताकि आप उसे पेस्ट कर
सकें।

- यह 48 घंटे बाद काम करना बंद कर देता है।
- रिमोट एक्सेस बंद हो, तो यह सिर्फ़ आपके घर के नेटवर्क से काम करता है।
- जिसके पास लिंक है, वह उसकी मियाद खत्म होने तक फ़ाइल डाउनलोड कर सकता है:
  इसे उतनी ही सावधानी से साझा करें जितनी फ़ाइल को।

??? info "सर्वर API के ज़रिए"

    सिर्फ़ एडमिन लिंक बना सकते हैं, उनकी सूची देख सकते हैं और उन्हें रद्द कर
    सकते हैं। ऐप सिर्फ़ लिंक बनाते हैं; सूची देखना और रद्द करना API से होता
    है (`GET /api/v1/admin/share-links`, `DELETE /api/v1/share-links/{id}`)।
    API से एक लिंक 72 घंटे तक चल सकता है और उसे कुछ तय डाउनलोड तक सीमित किया
    जा सकता है (`POST /api/v1/media/{id}/share`)।

<!-- sources
create user / edit user: frontend/apps/web/src/features/admin/CreateUserForm.tsx, EditUserModal.tsx (CreateProfileDialog), UserRow.tsx (edit, impersonate, libraries, bitrate, enable/disable, delete) ; i18n admin.users.createUser, username, password, admin, libraryAccessTitle, maxProfiles, maxDevicesPerProfile, impersonate, exitImpersonation ; common.enable, disable, delete
invites: frontend/apps/web/src/features/admin/CreateInviteForm.tsx, InviteLinkRow.tsx ; i18n admin.users.maxUsesLabel, expiresAtLabel, inviteLibraries, inviteMaxProfilesLabel, inviteIsAdmin, inviteLinks, copyLink, revoke ; internal/app/user/access_service.go (RegisterWithInvite, RevokeInviteLink)
bitrate: frontend/apps/web/src/features/admin/users-constants.ts BITRATE_OPTIONS (1-40 Mbps) ; internal/app/user/bitrate_limit.go
max devices per profile = concurrent active playback sessions of the profile: internal/app/playback/command_service.go (DeviceQuotaExceeded, ErrMaxDevicesPerProfile)
profiles: frontend/apps/web/src/features/profile/EditProfileDialog.tsx (isKids, maxAge kids-only, pin, region, locale), CreateProfileDialog.tsx, ProfileManagerList.tsx (Clock on kids profiles) ; i18n auth.profile.manage.createProfile, fields.*, settings.parental.*, settings.parental.defaultMaxAge ; errors.auth.pin_required_for_non_kids, parental_needs_non_kids
kids invariants: internal/app/user/user_service.go checkProfileInvariants (ErrKidsRequiresPIN, ErrAdminCannotBeKids, ErrMaxProfilesReached) ; service.go ErrPINRequired ; internal/domain/user/model.go EffectiveParental, DefaultKidsMaxAge = 12
rating region: internal/pkg/region/region.go Resolve (profile region, then locale, then GB ; server region passed empty) ; internal/adapters/driving/http/parental.go BlockedByParental (WorstCaseMinAge, worst < 0 blocked) ; grpcapi/library_handler_parental.go
server-side limit, fail closed, admins exempt: internal/adapters/driving/http/parental.go checkParental ; grpcapi/library_handler_parental.go
downloads: internal/adapters/driving/http/compat_download_handler.go (checkParental) ; frontend/apps/mobile/src/lib/offlineAccess.ts
library access: internal/app/user/access_service.go (GrantMany, RevokeAllLibraryAccess) ; UserRow hides the Libraries button for admins
requests: i18n admin.mediaRequests.* (approve, reject, later, tabAccess, accessDefaultLabel, accessOverridesTitle) ; requests.*
requests handed to a plugin: internal/app/mediarequest/fulfiller.go - onAnswered, send, outcome, Resend, Confirm ; fulfiller_test.go ; frontend/apps/web/src/features/requests/RequestFulfillment.tsx ; i18n admin.mediaRequests.tabPlugin, fulfiller.*, handOver.*, requests.progress.*
share links: internal/adapters/driving/grpcapi/interceptors/rbac.go (ShareService RoleAdmin) ; grpcapi/share_handler.go (48 h default) ; internal/app/media/share_service.go (max 72 h, maxViews) ; http/share_download_handler.go (no auth) ; cmd/evey/gateway.go - networkGateExempt (share not exempt) ; frontend/apps/web/src/features/library/ShareLinkButton.tsx, mobile media/[id].tsx (isAdmin) ; proto/evey/v1/share.proto
PIN lockout: internal/app/user/pin_attempts.go - Attempt (lock check, compare and count as one step), pinTiers, Reset ; internal/adapters/driving/http/auth_handler.go - resetLockout ; profile_schedule.go Unlock counts on the adult profiles tried
opening hours: internal/domain/user/schedule.go - AccessSchedule, DefaultKidsSchedule, Window, AccessAt, OverrideUntil ; internal/app/user/profile_schedule.go - Unlock (adult PIN only) ; internal/adapters/driving/http/profile_closed.go (httpAuthMiddleware, httpStreamAuthMiddleware) ; grpcapi/interceptors/profile_hours.go ; grpcapi/playback_closing_soon.go (closingWarnLead 10 min) ; internal/app/config/timezone.go - KeyServerTimezone ; postgres profile_repo.go - scheduleFromJSON (unreadable = closed) ; i18n auth.profile.schedule.*, auth.profile.locked.*, admin.serverConfig.timezone
home: internal/app/feed/* ; internal/domain/playback/model.go - MinResumeRailPosition ; internal/adapters/driven/postgres/watch_progress_resume_rail_test.go ; i18n admin.serverConfig.feedConfig.*, media.home.*, common.feeds.labels.resume_playback
first profile named after the username: internal/app/user/user_service.go, access_service.go - RegisterWithInvite (NewProfile with u.Username)
invite link built from the admin's browser address: frontend/apps/web/src/features/admin/InviteLinkRow.tsx - inviteUrl (window.location.origin)
requester notified of the answer: internal/app/mediarequest/service.go - Answer ; i18n notifications push.request_answered
labels: i18n auth.profile.schedule.enable, modeWeek, modeDaily ; auth.profile.locked.pinLabel, switchProfile ; media.shareLink ; admin.users.admin, libraries, bitrate, inviteIsAdmin, revoke
-->
