@import AuthenticationServices;
@import UIKit;
#import "LocalVault.h"

// No records are indexed outside the encrypted vault. The system opens the
// picker, then the owner authenticates and explicitly selects one account.
@interface KFCredentialProvider : ASCredentialProviderViewController
@property(nonatomic, strong) MobileVault *vault;
@property(nonatomic, strong) UIStackView *stack;
@property(nonatomic, strong) UITextField *password;
@property(nonatomic, strong) UILabel *message;
@property(nonatomic, copy) NSArray<NSString *> *services;
@property(nonatomic) BOOL codes;
@property(nonatomic, strong) ASPasswordCredential *offered;
@property(nonatomic, strong) UITextField *factor;
@property(nonatomic) BOOL busy;
@property(nonatomic) NSUInteger generation;
@end

@implementation KFCredentialProvider

- (void)viewDidLoad {
    [super viewDidLoad];
    self.view.backgroundColor = UIColor.systemBackgroundColor;
    UIScrollView *scroll = [UIScrollView new];
    scroll.translatesAutoresizingMaskIntoConstraints = NO;
    [self.view addSubview:scroll];
    self.stack = [UIStackView new];
    self.stack.translatesAutoresizingMaskIntoConstraints = NO;
    self.stack.axis = UILayoutConstraintAxisVertical;
    self.stack.spacing = 12;
    [scroll addSubview:self.stack];
    [NSLayoutConstraint activateConstraints:@[
        [scroll.topAnchor constraintEqualToAnchor:self.view.safeAreaLayoutGuide.topAnchor],
        [scroll.bottomAnchor constraintEqualToAnchor:self.view.keyboardLayoutGuide.topAnchor],
        [scroll.leadingAnchor constraintEqualToAnchor:self.view.safeAreaLayoutGuide.leadingAnchor],
        [scroll.trailingAnchor constraintEqualToAnchor:self.view.safeAreaLayoutGuide.trailingAnchor],
        [self.stack.widthAnchor constraintEqualToAnchor:scroll.frameLayoutGuide.widthAnchor constant:-32],
        [self.stack.topAnchor constraintEqualToAnchor:scroll.contentLayoutGuide.topAnchor constant:16],
        [self.stack.bottomAnchor constraintEqualToAnchor:scroll.contentLayoutGuide.bottomAnchor constant:-16],
        [self.stack.leadingAnchor constraintEqualToAnchor:scroll.contentLayoutGuide.leadingAnchor constant:16],
        [self.stack.trailingAnchor constraintEqualToAnchor:scroll.contentLayoutGuide.trailingAnchor constant:-16]
    ]];
}

- (void)addButton:(NSString *)label action:(void (^)(KFCredentialProvider *))action {
    __weak KFCredentialProvider *weakSelf = self;
    UIButton *button = [UIButton buttonWithType:UIButtonTypeSystem];
    [button setTitle:label forState:UIControlStateNormal];
    button.titleLabel.numberOfLines = 0;
    [button.heightAnchor constraintGreaterThanOrEqualToConstant:44].active = YES;
    [button addAction:[UIAction actionWithHandler:^(__kindof UIAction *a) {
        KFCredentialProvider *owner = weakSelf;
        if (owner) action(owner);
    }] forControlEvents:UIControlEventTouchUpInside];
    [self.stack addArrangedSubview:button];
}

- (void)reset {
    self.generation++;
    self.busy = NO;
    [self.vault lock];
    self.vault = nil;
    self.password.text = @"";
    self.factor.text = @"";
    self.offered = nil;
    for (UIView *view in self.stack.arrangedSubviews) [view removeFromSuperview];
}

- (void)cancel {
    [self reset];
    [self.extensionContext cancelRequestWithError:[NSError errorWithDomain:ASExtensionErrorDomain
        code:ASExtensionErrorCodeUserCanceled userInfo:nil]];
}

- (void)viewDidDisappear:(BOOL)animated {
    [super viewDidDisappear:animated];
    [self reset];
}

- (void)prepareCredentialListForServiceIdentifiers:(NSArray<ASCredentialServiceIdentifier *> *)identifiers {
    [self prepare:identifiers codes:NO];
}

- (void)prepareOneTimeCodeCredentialListForServiceIdentifiers:(NSArray<ASCredentialServiceIdentifier *> *)identifiers {
    [self prepare:identifiers codes:YES];
}

- (void)prepare:(NSArray<ASCredentialServiceIdentifier *> *)identifiers codes:(BOOL)codes {
    [self loadViewIfNeeded];
    [self reset];
    self.codes = codes;
    NSMutableOrderedSet *targets = [NSMutableOrderedSet orderedSet];
    for (ASCredentialServiceIdentifier *service in identifiers) {
        NSString *value = service.identifier;
        if (service.type == ASCredentialServiceIdentifierTypeDomain) {
            NSCharacterSet *valid = [NSCharacterSet characterSetWithCharactersInString:@"abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789.-"];
            if ([value rangeOfCharacterFromSet:valid.invertedSet].location != NSNotFound) continue;
            value = [@"https://" stringByAppendingString:value];
        } else if (service.type != ASCredentialServiceIdentifierTypeURL) continue;
        NSURLComponents *url = [NSURLComponents componentsWithString:value];
        if (![url.scheme.lowercaseString isEqual:@"https"] || !url.host.length || url.user || url.password) continue;
        [targets addObject:value];
    }
    self.services = targets.array;
    [self addButton:@"Cancel" action:^(KFCredentialProvider *owner) { [owner cancel]; }];
    self.message = [UILabel new];
    self.message.numberOfLines = 0;
    [self.stack addArrangedSubview:self.message];
    if (!self.services.count || ![LocalVault origin].length) {
        self.message.text = @"No eligible service or local vault. Sync in Keyfold first.";
        return;
    }
    self.message.text = codes ? @"Unlock Keyfold for a verification code" : @"Unlock Keyfold for a password";
    self.password = [UITextField new];
    self.password.placeholder = @"Master password";
    self.password.secureTextEntry = YES;
    self.password.borderStyle = UITextBorderStyleRoundedRect;
    [self.stack addArrangedSubview:self.password];
    [self addButton:@"Unlock" action:^(KFCredentialProvider *owner) {
        if (owner.password.text.length) [owner unlock:owner.password.text];
    }];
    [self addButton:@"Use biometrics" action:^(KFCredentialProvider *owner) { [owner unlock:nil]; }];
    NSUInteger generation = self.generation;
    __weak KFCredentialProvider *weakSelf = self;
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 60 * NSEC_PER_SEC), dispatch_get_main_queue(), ^{
        if (weakSelf.generation == generation) [weakSelf cancel];
    });
}

- (void)unlock:(NSString *)password {
    if (self.busy || self.vault) return;
    self.busy = YES;
    self.password.text = @"";
    [self.view endEditing:YES];
    self.message.text = @"Unlocking…";
    NSUInteger generation = self.generation;
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
        MobileVault *vault = [LocalVault unlock:password];
        dispatch_async(dispatch_get_main_queue(), ^{
            if (generation != self.generation) { [vault lock]; return; }
            self.busy = NO;
            if (!vault) { self.message.text = @"Unlock canceled or unavailable. Try your master password."; return; }
            self.vault = vault;
            [self showAccounts];
        });
    });
}

- (void)showAccounts {
    for (UIView *view in self.stack.arrangedSubviews) [view removeFromSuperview];
    [self addButton:@"Cancel" action:^(KFCredentialProvider *owner) { [owner cancel]; }];
    self.message.text = @"No matching account";
    [self.stack addArrangedSubview:self.message];
    for (NSString *service in self.services) {
        NSString *json = [self.vault candidates:service codes:self.codes error:nil];
        if (!json.length) continue;
        NSArray *rows = [NSJSONSerialization JSONObjectWithData:[json dataUsingEncoding:NSUTF8StringEncoding] options:0 error:nil];
        for (NSDictionary *row in rows) {
            self.message.text = self.codes ? @"Choose a verification code" : @"Choose a login";
            NSURLComponents *url = [NSURLComponents componentsWithString:service];
            NSString *site = url.port ? [NSString stringWithFormat:@"%@:%@", url.host, url.port] : url.host;
            NSString *label = [NSString stringWithFormat:@"%@\n%@ • %@", site, row[@"Name"], row[@"Username"]];
            [self addButton:label action:^(KFCredentialProvider *owner) { [owner select:row service:service]; }];
        }
    }
}

- (void)select:(NSDictionary *)row service:(NSString *)service {
    if (![LocalVault isCurrent:self.vault]) { [self cancel]; return; }
    NSString *value = [self.vault fill:service key:row[@"ID"] codes:self.codes error:nil];
    if (!value.length) { [self cancel]; return; }
    [self reset];
    if (self.codes) {
        if (@available(iOS 18.0, *)) {
            ASOneTimeCodeCredential *code = [[ASOneTimeCodeCredential alloc] initWithCode:value];
            [self.extensionContext completeOneTimeCodeRequestWithSelectedCredential:code completionHandler:nil];
        } else [self cancel];
    } else {
        ASPasswordCredential *credential = [[ASPasswordCredential alloc] initWithUser:row[@"Username"] password:value];
        [self.extensionContext completeRequestWithSelectedCredential:credential completionHandler:nil];
    }
}

// Saving is always interactive. Earlier OS versions use the host app's
// authenticated Add or update login screen.
- (void)performSavePasswordRequestWithoutUserInteractionIfPossible:(ASSavePasswordRequest *)request {
    [self.extensionContext cancelRequestWithError:[NSError errorWithDomain:ASExtensionErrorDomain
        code:ASExtensionErrorCodeUserInteractionRequired userInfo:nil]];
}

- (void)prepareInterfaceForSavePasswordRequest:(ASSavePasswordRequest *)request {
    if (@available(iOS 26.2, *)) {
        [self prepare:@[request.serviceIdentifier] codes:NO];
        if (!self.services.count || ![LocalVault origin].length || !request.credential.password.length ||
            !request.credential.user.length) { [self cancel]; return; }
        self.offered = request.credential;
        for (UIView *view in self.stack.arrangedSubviews) [view removeFromSuperview];
        [self addButton:@"Cancel" action:^(KFCredentialProvider *owner) { [owner cancel]; }];
        NSURLComponents *url = [NSURLComponents componentsWithString:self.services.firstObject];
        self.message.text = [NSString stringWithFormat:@"Save to %@\n%@%@\n%@", [LocalVault origin],
            url.host, url.port ? [@":" stringByAppendingString:url.port.stringValue] : @"", self.offered.user];
        [self.stack addArrangedSubview:self.message];
        [self.stack addArrangedSubview:self.password];
        self.factor = [UITextField new];
        self.factor.placeholder = @"Verification code if required";
        self.factor.secureTextEntry = YES;
        self.factor.borderStyle = UITextBorderStyleRoundedRect;
        [self.stack addArrangedSubview:self.factor];
        [self addButton:@"Sign in and review" action:^(KFCredentialProvider *owner) { [owner reviewSave]; }];
    } else [self cancel];
}

- (void)reviewSave {
    if (self.busy || !self.password.text.length) return;
    self.busy = YES;
    NSString *password = self.password.text, *factor = self.factor.text;
    NSString *service = self.services.firstObject, *user = self.offered.user;
    self.password.text = @"";
    self.factor.text = @"";
    NSUInteger generation = self.generation;
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
        MobileVault *vault = [LocalVault unlock:password];
        NSString *target = nil;
        if ([vault signIn:password code:factor error:nil] && [vault sync:nil] && [LocalVault isCurrent:vault])
            target = [vault saveTarget:service username:user error:nil];
        dispatch_async(dispatch_get_main_queue(), ^{
            if (generation != self.generation) { [vault lock]; return; }
            if (!target.length) {
                [vault lock];
                self.message.text = @"Cannot verify account. Cancel and sync in Keyfold.";
                return;
            }
            self.vault = vault;
            self.password.hidden = YES;
            self.factor.hidden = YES;
            [self addButton:[target isEqual:@"new"] ? @"Confirm new login" : @"Confirm password update"
                action:^(KFCredentialProvider *owner) { [owner confirmSave:target]; }];
        });
    });
}

- (void)confirmSave:(NSString *)target {
    ASPasswordCredential *credential = self.offered;
    if (!credential) return;
    self.offered = nil;
    NSUInteger generation = self.generation;
    NSString *service = self.services.firstObject;
    MobileVault *vault = self.vault;
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
        BOOL saved = [LocalVault isCurrent:vault] &&
            [vault saveLogin:service username:credential.user value:credential.password target:target error:nil];
        dispatch_async(dispatch_get_main_queue(), ^{
            if (generation != self.generation) return;
            if (!saved) {
                [vault lock];
                self.message.text = @"Save could not be confirmed. Cancel and sync before retrying.";
                return;
            }
            [self reset];
            if (@available(iOS 26.2, *)) {
                [self.extensionContext completeSavePasswordRequestWithCompletionHandler:nil];
            }
        });
    });
}
@end
