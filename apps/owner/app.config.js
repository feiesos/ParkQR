// Dynamic app config: lets EAS Build inject google-services.json from a
// file environment variable (lightweight replacement for app.json overrides).
// Local development falls back to the gitignored apps/owner/google-services.json.
const appJson = require("./app.json");

module.exports = {
  ...appJson.expo,
  android: {
    ...appJson.expo.android,
    googleServicesFile:
      process.env.GOOGLE_SERVICES_JSON ||
      appJson.expo.android.googleServicesFile,
  },
};
