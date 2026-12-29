//
//  TurrnutBankingViewController.h
//  TurrnutRepublic
//
//  Created by Xander Gomez on 12/29/26.
//

#import <UIKit/UIKit.h>

NS_ASSUME_NONNULL_BEGIN

@interface TurrnutBankingViewController : UIViewController
@property (nonatomic, assign) IBOutlet UILabel *username;
@property (nonatomic, assign) IBOutlet UILabel *cash;

- (IBAction)getInfo:(id)sender;
@end

NS_ASSUME_NONNULL_END
