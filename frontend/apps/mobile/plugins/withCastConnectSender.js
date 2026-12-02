const { withAndroidManifest, AndroidConfig } = require("expo/config-plugins");

// Cast Connect, SENDER side: points the Cast SDK's OptionsProvider meta-data
// at OUR class (EveyCastOptionsProvider), which adds
// setAndroidReceiverCompatible(true) to the react-native-google-cast options.
//
// The package's plugin writes this meta-data with its own class; ours must
// therefore run AFTER it in app.json to overwrite the value. Without that the
// phone would never offer the Evey TV app and would always open the Web
// Receiver, even on a box that has the app installed.
const META = "com.google.android.gms.cast.framework.OPTIONS_PROVIDER_CLASS_NAME";
const PROVIDER = "com.evey.app.cast.EveyCastOptionsProvider";

function withCastConnectSender(config) {
  return withAndroidManifest(config, (cfg) => {
    const app = AndroidConfig.Manifest.getMainApplicationOrThrow(cfg.modResults);
    // addMetaDataItemToMainApplication replaces the value when the key already
    // exists, which is exactly the case here.
    AndroidConfig.Manifest.addMetaDataItemToMainApplication(app, META, PROVIDER);
    return cfg;
  });
}

module.exports = withCastConnectSender;
