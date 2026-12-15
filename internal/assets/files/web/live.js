// Keeps a page from the toolkit's web server in step with the app: when the
// app starts serving something else, or the archive on the page is deleted,
// the page goes to the server's main address to show what it serves now, and
// the list of archives reloads when it changes.
(function () {
  var me = document.currentScript;
  var serving = me.dataset.serving;
  var version = me.dataset.version; // of the list of archives, on that page
  var archive = me.dataset.archive; // the archive on this page
  var path = location.pathname;

  // Where the main address is, worked out from this page's own address where
  // possible, so it's right however the server is reached.
  var home = me.dataset.home || "/";
  if (archive) {
    var at = path.lastIndexOf("/" + archive + "/");
    if (at >= 0) home = path.slice(0, at + 1);
  } else if (version) {
    home = path.replace(/index\.html$/, "");
  }

  var links = document.querySelectorAll("a[data-home]");
  for (var i = 0; i < links.length; i++) links[i].href = home;

  function check() {
    fetch(home + "status.json", { cache: "no-store" })
      .then(function (r) { return r.ok ? r.json() : null; })
      .then(function (s) {
        if (!s) return;
        var gone = archive && (s.archives || []).indexOf(archive) < 0;
        if (s.serving !== serving || gone) location.href = home;
        else if (version && s.version !== version) location.reload();
      })
      .catch(function () {}) // the server is off for now
      .then(function () { setTimeout(check, 1500); });
  }
  setTimeout(check, 1500);
})();
