// expo-image reaches for the native module registry at import, which a test
// does not have; a screen that draws one without mocking it resolves here.
// Renders nothing: a per-file vi.mock takes precedence over this alias.
import React from "react";

export class Image extends React.Component {
  render() {
    return null;
  }
}
