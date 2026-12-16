//go:build darwin && cgo

package connector

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <Security/Security.h>
#include <CoreFoundation/CoreFoundation.h>
#include <stdlib.h>
#include <string.h>

static CFMutableDictionaryRef account_query(const char *service, const char *account) {
	CFStringRef s = CFStringCreateWithCString(NULL, service, kCFStringEncodingUTF8);
	CFStringRef a = CFStringCreateWithCString(NULL, account, kCFStringEncodingUTF8);
	CFMutableDictionaryRef query = CFDictionaryCreateMutable(NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFDictionarySetValue(query, kSecClass, kSecClassGenericPassword);
	CFDictionarySetValue(query, kSecAttrService, s);
	CFDictionarySetValue(query, kSecAttrAccount, a);
	CFRelease(s);
	CFRelease(a);
	return query;
}

static OSStatus get_credential(const char *service, const char *account, CFDataRef *data) {
	CFMutableDictionaryRef query = account_query(service, account);
	CFDictionarySetValue(query, kSecReturnData, kCFBooleanTrue);
	CFDictionarySetValue(query, kSecUseAuthenticationUI, kSecUseAuthenticationUIFail);
	OSStatus status = SecItemCopyMatching(query, (CFTypeRef *)data);
	CFRelease(query);
	return status;
}
*/
import "C"

import (
	"errors"
	"unsafe"
)

func readCredential(namespace, account string) ([]byte, error) {
	service, ref := C.CString(namespace), C.CString(account)
	defer C.free(unsafe.Pointer(service))
	defer C.free(unsafe.Pointer(ref))
	var data C.CFDataRef
	switch C.get_credential(service, ref, &data) {
	case C.errSecSuccess:
		defer C.CFRelease(C.CFTypeRef(data))
		return C.GoBytes(unsafe.Pointer(C.CFDataGetBytePtr(data)), C.int(C.CFDataGetLength(data))), nil
	case C.errSecItemNotFound:
		return nil, errNoCredential
	default:
		return nil, errors.New("GitHub Keychain read unavailable")
	}
}
