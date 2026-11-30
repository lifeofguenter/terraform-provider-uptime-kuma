resource "uptimekuma_remote_browser" "chrome" {
  name = "Browserless"
  url  = "ws://browserless.example.com:3000/chrome/playwright"
}

resource "uptimekuma_monitor" "checkout" {
  name              = "Checkout page"
  type              = "real-browser"
  url               = "https://shop.example.com/checkout"
  remote_browser_id = uptimekuma_remote_browser.chrome.id
}
