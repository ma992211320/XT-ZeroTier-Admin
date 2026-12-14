include $(TOPDIR)/rules.mk
PKG_NAME:=luci-app-kjrouter
PKG_VERSION:=1.1.9
PKG_RELEASE:=1
PKGARCH:=all
include $(INCLUDE_DIR)/package.mk

define Package/luci-app-kjrouter
  SECTION:=luci
  CATEGORY:=LuCI
  SUBMENU:=3. Applications
  TITLE:=KJ QWRT network connection
  DEPENDS:=+luci-base +rpcd +python3 +zerotier +ip-full +ca-bundle +openssl-util
  PKGARCH:=all
endef

define Package/luci-app-kjrouter/conffiles
/etc/kjrouter/device.json
/etc/kjrouter/release-public.pem
endef

define Build/Compile
endef

define Package/luci-app-kjrouter/install
	$(CP) ./root/* $(1)/
endef

define Package/luci-app-kjrouter/postinst
#!/bin/sh
[ -n "$$IPKG_INSTROOT" ] && exit 0
mkdir -p /etc/kjrouter/zerotier
chmod 700 /etc/kjrouter /etc/kjrouter/zerotier
if [ ! -f /etc/kjrouter/device.json ]; then
    (umask 077; echo '{}' > /etc/kjrouter/device.json)
fi
chmod 600 /etc/kjrouter/device.json
if ! grep -qxF '/etc/kjrouter/' /etc/sysupgrade.conf 2>/dev/null; then
    echo '/etc/kjrouter/' >> /etc/sysupgrade.conf
fi
rm -f /tmp/luci-indexcache /tmp/luci-indexcache.*
rm -rf /tmp/luci-modulecache
/etc/init.d/kjrouter enable
if [ "$$KJROUTER_UPGRADING" != 1 ]; then
    (sleep 2; /etc/init.d/kjrouter restart; /etc/init.d/rpcd restart) >/dev/null 2>&1 &
fi
exit 0
endef

define Package/luci-app-kjrouter/prerm
#!/bin/sh
[ -n "$$IPKG_INSTROOT" ] && exit 0
[ "$$KJROUTER_UPGRADING" = 1 ] && exit 0
# Only explicit removal stops the plugin; credentials and identity remain for reinstallation.
if [ "$$1" = remove ]; then
    echo '{}' | /usr/sbin/kjrouter logout >/dev/null 2>&1
    /etc/init.d/kjrouter stop
    /etc/init.d/kjrouter disable
fi
exit 0
endef

$(eval $(call BuildPackage,luci-app-kjrouter))
