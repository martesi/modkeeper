// Executed inside the reference page after its own in-memory bridge is installed.
function prepareWailsRegistryFixture(settings) {
  window.localStorage.setItem("mk-e2e-settings", JSON.stringify(settings));
  let current;
  Object.defineProperty(window, "__MK_WAILS_MOCK__", {
    configurable: true,
    get: () => current,
    set: (mock) => {
      if (mock?.commands?.getLibraryWorkspace) {
        const original = mock.commands.getLibraryWorkspace;
        mock.commands.getLibraryWorkspace = (...args) =>
          Promise.resolve(original(...args)).then((workspace) => {
            for (const library of workspace.libraries)
              library.sptVersion = "4.0.11";
            return workspace;
          });
      }
      current = mock;
    },
  });
}

function configureWailsRegistryMock() {
  if (!window.__MK_WAILS_MOCK__?.commands)
    throw new Error("Wails mock transport missing");
  // The reference repository chooses its built-in browser data unless isWails
  // sees an environment. Preserve any runtime properties already on the page.
  window._wails = {
    ...window._wails,
    environment: { ...window._wails?.environment, OS: "linux" },
  };
  window.__MK_WAILS_MOCK__.commands.forgeSearch = (...args) =>
    window.registryFixtureSearch(...args);
}

module.exports = { configureWailsRegistryMock, prepareWailsRegistryFixture };
