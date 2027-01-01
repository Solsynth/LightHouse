package model

import "gorm.io/gorm"

// MediaProxy rewrites third-party image URLs to signed Blade relay URLs. The
// app bootstrap installs one; a nil proxy leaves every helper a no-op, which is
// what standalone and test builds use.
type MediaProxy interface {
	URL(string) string
	Unwrap(string) string
}

// Proxy is the process-wide media proxy. Hooks and response helpers read it at
// call time so the bootstrap can install it after the models are compiled in.
var Proxy MediaProxy

// ProxyString rewrites one URL through the media proxy.
func ProxyString(raw string) string {
	if Proxy == nil || raw == "" {
		return raw
	}
	return Proxy.URL(raw)
}

// ProxyURL rewrites one optional URL through the media proxy.
func ProxyURL(value *string) *string {
	if Proxy == nil || value == nil || *value == "" {
		return value
	}
	rewritten := Proxy.URL(*value)
	if rewritten == *value {
		return value
	}
	return &rewritten
}

// UnwrapURL returns the canonical form of one optional URL. It is the inverse
// of ProxyURL and keeps a stored column free of relay URLs.
func UnwrapURL(value *string) *string {
	if Proxy == nil || value == nil || *value == "" {
		return value
	}
	canonical := Proxy.Unwrap(*value)
	if canonical == *value {
		return value
	}
	return &canonical
}

// ProxyCatalogItem rewrites the artwork a catalog row carries.
func ProxyCatalogItem(item *CatalogItem) {
	if item == nil {
		return
	}
	item.ArtworkURL = ProxyURL(item.ArtworkURL)
	item.BannerURL = ProxyURL(item.BannerURL)
}

// UnwrapCatalogItem restores canonical artwork URLs before a catalog row is
// persisted.
func UnwrapCatalogItem(item *CatalogItem) {
	if item == nil {
		return
	}
	item.ArtworkURL = UnwrapURL(item.ArtworkURL)
	item.BannerURL = UnwrapURL(item.BannerURL)
}

// ProxyScrobble rewrites the artwork of a scrobble and of its embedded catalog
// item.
func ProxyScrobble(item *Scrobble) {
	if item == nil {
		return
	}
	item.ArtworkURL = ProxyURL(item.ArtworkURL)
	ProxyCatalogItem(item.CatalogItem)
}

// UnwrapScrobble restores canonical artwork URLs before a scrobble is saved.
func UnwrapScrobble(item *Scrobble) {
	if item == nil {
		return
	}
	item.ArtworkURL = UnwrapURL(item.ArtworkURL)
	UnwrapCatalogItem(item.CatalogItem)
}

// ProxySession rewrites every image a live session carries.
func ProxySession(item *ActiveSession) {
	if item == nil {
		return
	}
	item.ArtworkURL = ProxyURL(item.ArtworkURL)
	item.LargeImage = ProxyURL(item.LargeImage)
	item.SmallImage = ProxyURL(item.SmallImage)
	ProxyCatalogItem(item.CatalogItem)
}

// UnwrapSession restores canonical image URLs before a session is saved.
func UnwrapSession(item *ActiveSession) {
	if item == nil {
		return
	}
	item.ArtworkURL = UnwrapURL(item.ArtworkURL)
	item.LargeImage = UnwrapURL(item.LargeImage)
	item.SmallImage = UnwrapURL(item.SmallImage)
	UnwrapCatalogItem(item.CatalogItem)
}

// ProxyCollection rewrites a collection's artwork, its items and the catalog
// rows they embed.
func ProxyCollection(item *Collection) {
	if item == nil {
		return
	}
	item.ArtworkURL = ProxyURL(item.ArtworkURL)
	for index := range item.Items {
		ProxyCollectionItem(&item.Items[index])
	}
}

// UnwrapCollection restores canonical artwork URLs before a collection is
// saved.
func UnwrapCollection(item *Collection) {
	if item == nil {
		return
	}
	item.ArtworkURL = UnwrapURL(item.ArtworkURL)
	for index := range item.Items {
		UnwrapCollectionItem(&item.Items[index])
	}
}

// ProxyCollectionItem rewrites the catalog artwork an entry embeds.
func ProxyCollectionItem(item *CollectionItem) {
	if item == nil {
		return
	}
	ProxyCatalogItem(item.CatalogItem)
}

// UnwrapCollectionItem restores canonical artwork URLs before an entry is
// saved.
func UnwrapCollectionItem(item *CollectionItem) {
	if item == nil {
		return
	}
	UnwrapCatalogItem(item.CatalogItem)
}

// AfterFind projects a catalog row for the wire; BeforeSave keeps the stored
// column canonical, so a wire object read and saved back cannot persist a relay
// URL.
func (item *CatalogItem) AfterFind(*gorm.DB) error {
	ProxyCatalogItem(item)
	return nil
}

func (item *CatalogItem) BeforeSave(*gorm.DB) error {
	UnwrapCatalogItem(item)
	return nil
}

func (item *Scrobble) AfterFind(*gorm.DB) error {
	ProxyScrobble(item)
	return nil
}

func (item *Scrobble) BeforeSave(*gorm.DB) error {
	UnwrapScrobble(item)
	return nil
}

func (item *ActiveSession) AfterFind(*gorm.DB) error {
	ProxySession(item)
	return nil
}

func (item *ActiveSession) BeforeSave(*gorm.DB) error {
	UnwrapSession(item)
	return nil
}

func (item *Collection) AfterFind(*gorm.DB) error {
	ProxyCollection(item)
	return nil
}

func (item *Collection) BeforeSave(*gorm.DB) error {
	UnwrapCollection(item)
	return nil
}
