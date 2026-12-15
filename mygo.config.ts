// MyGo reads this file with Node: plain default export, no imports needed.
// The installed CLI is v1.0.0-beta.12 (installed with Go); npm scripts call it
// from PATH, matching the github.com/egoist/mygo version in go.mod.

type FileAssociation = {
  ext: string[];
  name: string;
  mimeType: string;
  role: "Editor" | "Viewer";
};

type MygoConfig = {
  name: string;
  slug: string;
  identifier: string;
  version: string;
  devUrl: string;
  devCommand: string;
  buildCommand: string;
  frontendDist: string;
  bindings: string;
  out: string;
  icon: string;
  resourcesExclude: string[];
  fileAssociations: FileAssociation[];
  windows: {
    displayName: string;
    installDirName: string;
    installerInclude: string;
  };
};

const config: MygoConfig = {
  name: "Wenshu",
  slug: "wenshu",
  identifier: "cn.paperreader.app.wenshu",
  version: "0.16.0",
  devUrl: "http://localhost:5173",
  devCommand: "npm run dev:web",
  buildCommand: "npm run build:web",
  frontendDist: "dist",
  bindings: "src/mygo.ts",
  out: "release",
  icon: "resources/icon.png",
  // The tiny OCR model is embedded in the executable with go:embed; keep the
  // source files in resources for `go build`, but do not copy them next to the
  // exe or into the installer a second time.
  resourcesExclude: ["ocr-models"],
  fileAssociations: [
    {
      ext: ["pdf"],
      name: "PDF 文档",
      mimeType: "application/pdf",
      role: "Viewer",
    },
  ],
  windows: {
    displayName: "文疏",
    installDirName: "Wenshu",
    installerInclude: "build/installer.nsh",
  },
};

export default config;
