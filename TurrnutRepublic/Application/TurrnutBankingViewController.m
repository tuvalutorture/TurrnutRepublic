//
//  TurrnutBankingViewController.m
//  TurrnutRepublic
//
//  Created by Xander Gomez on 12/29/26.
//

#import "TurrnutBankingViewController.h"

@interface TurrnutBankingViewController ()

@end

@implementation TurrnutBankingViewController
- (void)loadView {
    [[NSBundle mainBundle] loadNibNamed:@"TurrnutBankingViewController" owner:self options:nil];
}


- (void)viewDidLoad {
    [super viewDidLoad];
    // Do any additional setup after loading the view from its nib.
}

/*
#pragma mark - Navigation

// In a storyboard-based application, you will often want to do a little preparation before navigation
- (void)prepareForSegue:(UIStoryboardSegue *)segue sender:(id)sender {
    // Get the new view controller using [segue destinationViewController].
    // Pass the selected object to the new view controller.
}
*/

- (IBAction)getInfo:(id)sender {
    NSURLSession *session = [NSURLSession sharedSession];
    NSMutableURLRequest *req = [NSMutableURLRequest requestWithURL:[NSURL URLWithString:[NSString stringWithFormat:@"%@/users?ID=123", [[NSBundle mainBundle] objectForInfoDictionaryKey:@"AppURL"]]]];
    req.HTTPMethod = @"GET";
    [[session dataTaskWithRequest:req completionHandler:^(NSData * _Nullable data, NSURLResponse * _Nullable response, NSError * _Nullable error) {
        NSError *jerror = nil;
        NSDictionary *dict = [NSJSONSerialization JSONObjectWithData:data options:NSJSONReadingTopLevelDictionaryAssumed error:&jerror];
        NSLog(dict ? @"we have a dict" : @"we do not have a dict");
        [self.username performSelectorOnMainThread:@selector(setText:) withObject:[NSString stringWithFormat:@"Good afternoon, %@", [dict objectForKey:@"username"]] waitUntilDone:YES];
        [self.cash performSelectorOnMainThread:@selector(setText:) withObject:[NSString stringWithFormat:@"You have %d turrcoins.", [[dict objectForKey:@"money"] intValue]] waitUntilDone:YES];
    }] resume];
}

@end
