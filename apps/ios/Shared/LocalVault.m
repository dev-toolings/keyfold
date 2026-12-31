#import "LocalVault.h"
#import <objc/runtime.h>
@import Security;
@import LocalAuthentication;

static char revisionKey;

@implementation LocalVault

+ (NSURL *)file:(NSString *)name {
    NSURL *root = [NSFileManager.defaultManager containerURLForSecurityApplicationGroupIdentifier:@"group.app.keyfold.mobile"];
    return [root URLByAppendingPathComponent:name];
}

+ (NSDictionary *)saved {
    NSURL *url = [self file:@"vault"];
    NSData *data = url ? [NSData dataWithContentsOfURL:url] : nil;
    if (!data) return nil;
    NSDictionary *saved = [NSPropertyListSerialization propertyListWithData:data options:NSPropertyListImmutable format:nil error:nil];
    return [saved isKindOfClass:NSDictionary.class] ? saved : nil;
}

+ (NSString *)origin { return [self saved][@"origin"]; }

+ (BOOL)save:(NSDictionary *)record {
    NSURL *url = [self file:@"vault"];
    if (!url) return NO;
    NSData *data = [NSPropertyListSerialization dataWithPropertyList:record format:NSPropertyListBinaryFormat_v1_0 options:0 error:nil];
    // Exclude the containing directory so the first atomic replacement is covered.
    if (![[url URLByDeletingLastPathComponent] setResourceValue:@YES forKey:NSURLIsExcludedFromBackupKey error:nil]) return NO;
    return [data writeToURL:url options:NSDataWritingAtomic | NSDataWritingFileProtectionComplete error:nil];
}

+ (NSDictionary *)query {
    return @{(__bridge id)kSecClass: (__bridge id)kSecClassGenericPassword,
             (__bridge id)kSecAttrService: @"app.keyfold.device",
             (__bridge id)kSecAttrAccount: @"local"};
}

+ (BOOL)commit:(MobileVault *)vault origin:(NSString *)origin {
    NSData *copy = [vault sync:nil];
    if (!copy) return NO;
    NSString *revision = NSUUID.UUID.UUIDString;
    if (![self save:@{@"origin": origin, @"master": copy, @"revision": revision}]) return NO;
    objc_setAssociatedObject(vault, &revisionKey, revision, OBJC_ASSOCIATION_COPY);
    SecItemDelete((__bridge CFDictionaryRef)[self query]);
    return YES;
}

+ (BOOL)enableBiometrics:(MobileVault *)vault {
    NSMutableDictionary *saved = [[self saved] mutableCopy];
    if (!saved || ![self isCurrent:vault]) return NO;
    unsigned char random[32];
    if (SecRandomCopyBytes(kSecRandomDefault, sizeof random, random) != errSecSuccess) return NO;
    NSData *secret = [NSData dataWithBytes:random length:sizeof random];
    NSData *copy = [vault deviceCopy:[secret base64EncodedStringWithOptions:0] error:nil];
    if (!copy || ![saved[@"revision"] isEqual:[self saved][@"revision"]]) return NO;
    SecAccessControlRef control = SecAccessControlCreateWithFlags(NULL, kSecAttrAccessibleWhenPasscodeSetThisDeviceOnly,
        kSecAccessControlBiometryCurrentSet, NULL);
    if (!control) return NO;
    NSMutableDictionary *attributes = [[self query] mutableCopy];
    attributes[(__bridge id)kSecAttrAccessControl] = CFBridgingRelease(control);
    attributes[(__bridge id)kSecValueData] = secret;
    SecItemDelete((__bridge CFDictionaryRef)[self query]);
    if (SecItemAdd((__bridge CFDictionaryRef)attributes, NULL) != errSecSuccess) return NO;
    saved[@"device"] = copy;
    if ([self save:saved]) return YES;
    SecItemDelete((__bridge CFDictionaryRef)[self query]);
    return NO;
}

+ (MobileVault *)unlock:(NSString *)password {
    NSDictionary *record = [self saved];
    if (!record) return nil;
    MobileVault *vault = MobileNewVault(record[@"origin"], nil);
    NSData *data = record[@"master"];
    if (!password) {
        data = record[@"device"];
        if (!data) return nil;
        NSMutableDictionary *query = [[self query] mutableCopy];
        query[(__bridge id)kSecReturnData] = @YES;
        LAContext *context = [LAContext new];
        context.localizedReason = @"Unlock Keyfold";
        query[(__bridge id)kSecUseAuthenticationContext] = context;
        CFTypeRef result = NULL;
        if (SecItemCopyMatching((__bridge CFDictionaryRef)query, &result) != errSecSuccess) return nil;
        NSData *secret = CFBridgingRelease(result);
        password = [secret base64EncodedStringWithOptions:0];
    }
    if (![vault unlock:data password:password error:nil]) return nil;
    if (![record[@"revision"] isEqual:[self saved][@"revision"]]) {
        [vault lock];
        return nil;
    }
    objc_setAssociatedObject(vault, &revisionKey, record[@"revision"], OBJC_ASSOCIATION_COPY);
    return vault;
}

+ (BOOL)isCurrent:(MobileVault *)vault {
    NSString *revision = objc_getAssociatedObject(vault, &revisionKey);
    return vault.lastSync > 0 && [revision isEqual:[self saved][@"revision"]];
}

+ (BOOL)remove {
    SecItemDelete((__bridge CFDictionaryRef)[self query]);
    NSURL *url = [self file:@"vault"];
    return url && (![NSFileManager.defaultManager fileExistsAtPath:url.path] ||
                   [NSFileManager.defaultManager removeItemAtURL:url error:nil]);
}
@end
