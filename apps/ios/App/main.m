@import UIKit;
#import "LocalVault.h"

@interface VaultController : UIViewController
@property(nonatomic, strong) MobileVault *vault;
@property(nonatomic, strong) UIStackView *stack;
@property(nonatomic, strong) UILabel *status;
@property(nonatomic, strong) NSTimer *idle;
@property(nonatomic, strong) dispatch_queue_t work;
@property(nonatomic) BOOL online;
@property(nonatomic) NSUInteger generation;
@property(nonatomic, copy) NSString *origin;
@property(nonatomic) NSInteger clipboardGeneration;
@end

@implementation VaultController

- (void)viewDidLoad {
    [super viewDidLoad];
    self.work = dispatch_queue_create("app.keyfold.operations", DISPATCH_QUEUE_SERIAL);
    self.view.backgroundColor = UIColor.systemBackgroundColor;
    UIScrollView *scroll = [UIScrollView new];
    scroll.translatesAutoresizingMaskIntoConstraints = NO;
    self.stack = [UIStackView new];
    self.stack.translatesAutoresizingMaskIntoConstraints = NO;
    self.stack.axis = UILayoutConstraintAxisVertical;
    self.stack.spacing = 12;
    [self.view addSubview:scroll];
    [scroll addSubview:self.stack];
    UILayoutGuide *safe = self.view.safeAreaLayoutGuide;
    UILayoutGuide *content = scroll.contentLayoutGuide;
    [NSLayoutConstraint activateConstraints:@[
        [scroll.leadingAnchor constraintEqualToAnchor:safe.leadingAnchor],
        [scroll.trailingAnchor constraintEqualToAnchor:safe.trailingAnchor],
        [scroll.topAnchor constraintEqualToAnchor:safe.topAnchor],
        [scroll.bottomAnchor constraintEqualToAnchor:self.view.keyboardLayoutGuide.topAnchor],
        [self.stack.widthAnchor constraintEqualToAnchor:scroll.frameLayoutGuide.widthAnchor constant:-40],
        [self.stack.topAnchor constraintEqualToAnchor:content.topAnchor constant:20],
        [self.stack.bottomAnchor constraintEqualToAnchor:content.bottomAnchor constant:-20],
        [self.stack.leadingAnchor constraintEqualToAnchor:content.leadingAnchor constant:20],
        [self.stack.trailingAnchor constraintEqualToAnchor:content.trailingAnchor constant:-20]
    ]];
    [self login];
}

- (void)resetTimer {
    [self.idle invalidate];
    __weak VaultController *owner = self;
    self.idle = [NSTimer scheduledTimerWithTimeInterval:300 repeats:NO block:^(NSTimer *timer) {
        [owner lock];
    }];
}

- (void)lock {
    self.generation++;
    if (self.clipboardGeneration && self.clipboardGeneration == UIPasteboard.generalPasteboard.changeCount) {
        UIPasteboard.generalPasteboard.items = @[];
    }
    self.clipboardGeneration = 0;
    [self dismissViewControllerAnimated:NO completion:nil];
    [self.idle invalidate];
    self.stack.userInteractionEnabled = YES;
    MobileVault *previous = self.vault;
    self.vault = nil;
    self.online = NO;
    dispatch_async(self.work, ^{ [previous lock]; });
    [self login];
}

- (void)screen {
    [self.view endEditing:YES];
    for (UIView *view in self.stack.arrangedSubviews) [view removeFromSuperview];
    UILabel *title = [UILabel new];
    title.text = @"Keyfold";
    title.font = [UIFont preferredFontForTextStyle:UIFontTextStyleLargeTitle];
    [self.stack addArrangedSubview:title];
    self.status = [UILabel new];
    self.status.numberOfLines = 0;
    [self.stack addArrangedSubview:self.status];
}

- (UITextField *)field:(NSString *)title secret:(BOOL)secret {
    UITextField *input = [UITextField new];
    input.borderStyle = UITextBorderStyleRoundedRect;
    input.secureTextEntry = secret;
    input.autocorrectionType = UITextAutocorrectionTypeNo;
    input.autocapitalizationType = UITextAutocapitalizationTypeNone;
    input.placeholder = title;
    input.accessibilityLabel = title;
    [input.heightAnchor constraintGreaterThanOrEqualToConstant:44].active = YES;
    [self.stack addArrangedSubview:input];
    return input;
}

- (void)button:(NSString *)label action:(void (^)(VaultController *))action {
    __weak VaultController *owner = self;
    UIButtonConfiguration *style = UIButtonConfiguration.tintedButtonConfiguration;
    style.title = label;
    UIAction *handler = [UIAction actionWithHandler:^(UIAction *sender) {
        [owner resetTimer];
        action(owner);
    }];
    UIButton *button = [UIButton buttonWithConfiguration:style primaryAction:nil];
    [button addAction:handler forControlEvents:UIControlEventTouchUpInside];
    [button.heightAnchor constraintGreaterThanOrEqualToConstant:44].active = YES;
    [self.stack addArrangedSubview:button];
}

- (void)run:(BOOL (^)(void))operation done:(void (^)(void))success {
    NSUInteger generation = self.generation;
    self.stack.userInteractionEnabled = NO;
    self.status.text = @"Working…";
    dispatch_async(self.work, ^{
        BOOL ok = operation();
        dispatch_async(dispatch_get_main_queue(), ^{
            if (self.generation != generation) return;
            self.stack.userInteractionEnabled = YES;
            if (ok) { success(); return; }
            if (self.vault.rejected) {
                [LocalVault remove];
                [self lock];
            }
            self.status.text = @"Operation failed. Check your password, connection and latest sync.";
        });
    });
}

- (void)open:(NSString *)origin password:(NSString *)password code:(NSString *)code online:(BOOL)connect {
    __block MobileVault *next;
    [self run:^BOOL{
        if (!connect) {
            next = [LocalVault unlock:password];
            return next != nil;
        }
        next = MobileNewVault(origin, NULL);
        if (![next signIn:password code:code error:NULL] || ![LocalVault commit:next origin:origin]) {
            if (next.rejected) [LocalVault remove];
            [next lock];
            return NO;
        }
        return YES;
    } done:^{
        self.vault = next;
        self.origin = origin;
        self.online = connect;
        [self list:@""];
    }];
}

- (void)login {
    [self screen];
    UITextField *server = [self field:@"https://vault.example" secret:NO];
    server.text = [LocalVault origin];
    server.enabled = server.text.length == 0;
    UITextField *master = [self field:@"Master password" secret:YES];
    UITextField *factor = [self field:@"Verification code, if enabled" secret:YES];
    if (!server.enabled) {
        [self button:@"Unlock offline" action:^(VaultController *owner) {
            NSString *password = master.text;
            master.text = @"";
            [owner open:server.text password:password code:@"" online:NO];
        }];
        [self button:@"Unlock with biometrics" action:^(VaultController *owner) {
            [owner open:server.text password:nil code:@"" online:NO];
        }];
        [self removeButton];
    }
    [self button:@"Sign in and sync" action:^(VaultController *owner) {
        NSString *password = master.text, *code = factor.text;
        master.text = @""; factor.text = @"";
        [owner open:server.text password:password code:code online:YES];
    }];
}

- (void)removeButton {
    [self button:@"Sign out and remove local copy" action:^(VaultController *owner) {
        UIAlertController *alert = [UIAlertController alertControllerWithTitle:@"Remove the offline vault?"
            message:@"You will need the server to sign in again." preferredStyle:UIAlertControllerStyleAlert];
        [alert addAction:[UIAlertAction actionWithTitle:@"Cancel" style:UIAlertActionStyleCancel handler:nil]];
        [alert addAction:[UIAlertAction actionWithTitle:@"Remove" style:UIAlertActionStyleDestructive handler:^(UIAlertAction *action) {
            [owner run:^BOOL{ return [LocalVault remove]; } done:^{ [owner lock]; }];
        }]];
        [owner presentViewController:alert animated:YES completion:nil];
    }];
}

- (void)list:(NSString *)query {
    [self screen];
    MobileVault *vault = self.vault;
    NSString *origin = self.origin;
    self.status.text = [NSString stringWithFormat:@"%@ · %@ · Unreadable: %ld", self.online ? @"Synced" : @"Read only",
        [NSDate dateWithTimeIntervalSince1970:vault.lastSync], vault.unreadable];
    UITextField *search = [self field:@"Search" secret:NO];
    search.text = query;
    [self button:@"Search" action:^(VaultController *owner) { [owner list:search.text]; }];
    if (self.online) [self button:@"Add or update login" action:^(VaultController *owner) { [owner editLogin]; }];
    if (self.online) [self button:@"Sync" action:^(VaultController *owner) {
        [owner run:^BOOL{ return [LocalVault commit:vault origin:origin]; } done:^{ [owner list:query]; }];
    }];
    [self button:@"Enable biometric unlock" action:^(VaultController *owner) {
        [owner run:^BOOL{ return [LocalVault enableBiometrics:vault]; } done:^{
            owner.status.text = @"Biometrics enabled until the next sync.";
        }];
    }];
    [self button:@"Lock" action:^(VaultController *owner) { [owner lock]; }];
    [self removeButton];
    NSString *raw = [vault search:query error:NULL];
    if (!raw.length) return;
    NSArray *rows = [NSJSONSerialization JSONObjectWithData:[raw dataUsingEncoding:NSUTF8StringEncoding] options:0 error:NULL];
    for (NSDictionary *row in rows) {
        if ([row[@"Archived"] boolValue] || [row[@"Kind"] isEqual:@"project"]) continue;
        [self button:row[@"Name"] action:^(VaultController *owner) { [owner detail:row]; }];
    }
}

- (void)editLogin {
    [self screen];
    UITextField *service = [self field:@"https://website.example" secret:NO];
    UITextField *username = [self field:@"Username" secret:NO];
    [self button:@"Review destination" action:^(VaultController *owner) {
        NSString *site = service.text;
        NSString *user = username.text;
        MobileVault *vault = owner.vault;
        __block NSString *target;
        [owner run:^BOOL{
            NSError *error = nil;
            target = [vault saveTarget:site username:user error:&error];
            return !error && target.length > 0;
        } done:^{ [owner confirmLogin:site username:user target:target]; }];
    }];
    [self button:@"Cancel" action:^(VaultController *owner) { [owner list:@""]; }];
}

- (void)confirmLogin:(NSString *)site username:(NSString *)user target:(NSString *)target {
    [self screen];
    NSString *origin = self.origin;
    self.status.text = [NSString stringWithFormat:@"Vault: %@\n%@\n%@", origin, site, user];
    UITextField *password = [self field:@"New password" secret:YES];
    NSString *label = [target isEqual:@"new"] ? @"Create login" : @"Update matching login";
    [self button:label action:^(VaultController *owner) {
        NSString *value = password.text;
        password.text = @"";
        if (!value.length) return;
        MobileVault *vault = owner.vault;
        [owner run:^BOOL{
            return [vault saveLogin:site username:user value:value target:target error:NULL] && [LocalVault commit:vault origin:origin];
        } done:^{ [owner list:@""]; }];
    }];
    [self button:@"Cancel" action:^(VaultController *owner) { [owner list:@""]; }];
}

- (void)detail:(NSDictionary *)row {
    [self screen];
    self.status.text = row[@"Name"];
    MobileVault *vault = self.vault;
    UITextField *prompt = [row[@"Reprompt"] boolValue] ? [self field:@"Master password" secret:YES] : nil;
    NSString *key = row[@"ID"];
    for (NSString *field in @[@"username", @"value", @"note", @"totp"]) {
        [self button:[@"Copy " stringByAppendingString:field] action:^(VaultController *owner) {
            NSString *password = prompt.text ?: @"";
            prompt.text = @"";
            __block NSString *value;
            [owner run:^BOOL{
                NSError *err = nil;
                if ([field isEqual:@"totp"]) {
                    value = [vault code:key unixSeconds:(int64_t)NSDate.date.timeIntervalSince1970 password:password error:&err];
                } else {
                    NSString *raw = [vault read:key password:password error:&err];
                    if (err || !raw.length) return NO;
                    NSDictionary *item = [NSJSONSerialization JSONObjectWithData:[raw dataUsingEncoding:NSUTF8StringEncoding] options:0 error:&err];
                    value = item[field];
                }
                return !err && value.length > 0;
            } done:^{
                [UIPasteboard.generalPasteboard setItems:@[@{@"public.utf8-plain-text": value}]
                    options:@{UIPasteboardOptionLocalOnly: @YES, UIPasteboardOptionExpirationDate: [NSDate dateWithTimeIntervalSinceNow:30]}];
                owner.clipboardGeneration = UIPasteboard.generalPasteboard.changeCount;
                owner.status.text = @"Copied";
            }];
        }];
    }
    if (self.online && [@[@"login", @"token", @"note"] containsObject:row[@"Kind"]]) {
        UITextField *replacement = [self field:@"New value" secret:YES];
        NSString *origin = self.origin;
        [self button:@"Save new value" action:^(VaultController *owner) {
            NSString *value = replacement.text, *password = prompt.text ?: @"";
            replacement.text = @""; prompt.text = @"";
            if (!value.length) return;
            [owner run:^BOOL{
                return [vault updateValue:key value:value password:password error:NULL] && [LocalVault commit:vault origin:origin];
            } done:^{ [owner list:@""]; }];
        }];
    }
    [self button:@"Back to vault" action:^(VaultController *owner) { [owner list:@""]; }];
    [self button:@"Lock" action:^(VaultController *owner) { [owner lock]; }];
}

@end

@interface AppDelegate : UIResponder <UIApplicationDelegate>
@property(nonatomic,strong) UIWindow *window;
@property(nonatomic,strong) VaultController *controller;
@end

@implementation AppDelegate
- (BOOL)application:(UIApplication *)application didFinishLaunchingWithOptions:(NSDictionary *)options {
    self.window = [[UIWindow alloc] initWithFrame:UIScreen.mainScreen.bounds];
    self.controller = [VaultController new];
    self.window.rootViewController = self.controller;
    [self.window makeKeyAndVisible];
    return YES;
}
- (void)applicationWillResignActive:(UIApplication *)application { self.window.hidden = YES; }
- (void)applicationDidBecomeActive:(UIApplication *)application { self.window.hidden = NO; }
- (void)applicationDidEnterBackground:(UIApplication *)application { [self.controller lock]; }
@end

int main(int argc, char **argv) {
    @autoreleasepool { return UIApplicationMain(argc, argv, nil, NSStringFromClass(AppDelegate.class)); }
}
