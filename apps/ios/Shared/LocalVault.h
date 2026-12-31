@import Foundation;
@import Mobile;

@interface LocalVault : NSObject
+ (NSString *)origin;
+ (BOOL)commit:(MobileVault *)vault origin:(NSString *)origin;
+ (BOOL)enableBiometrics:(MobileVault *)vault;
+ (MobileVault *)unlock:(NSString *)password;
+ (BOOL)isCurrent:(MobileVault *)vault;
+ (BOOL)remove;
@end
