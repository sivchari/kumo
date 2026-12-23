# The attachment moved to a second target group and the group grown.
data "aws_ami" "al2023" {
  owners = ["amazon"]

  filter {
    name   = "name"
    values = ["al2023-ami-2023.*-x86_64"]
  }
}

resource "aws_vpc" "this" {
  cidr_block = "10.58.0.0/16"
}

resource "aws_subnet" "a" {
  vpc_id            = aws_vpc.this.id
  cidr_block        = "10.58.1.0/24"
  availability_zone = "us-east-1a"
}

resource "aws_subnet" "b" {
  vpc_id            = aws_vpc.this.id
  cidr_block        = "10.58.2.0/24"
  availability_zone = "us-east-1b"
}

resource "aws_lb_target_group" "blue" {
  name     = "tf-autoscaling-attachment-blue"
  port     = 80
  protocol = "HTTP"
  vpc_id   = aws_vpc.this.id
}

resource "aws_lb_target_group" "green" {
  name     = "tf-autoscaling-attachment-green"
  port     = 80
  protocol = "HTTP"
  vpc_id   = aws_vpc.this.id
}

resource "aws_launch_configuration" "this" {
  name          = "tf-autoscaling-attachment-lc"
  image_id      = data.aws_ami.al2023.id
  instance_type = "t3.micro"
}

resource "aws_autoscaling_group" "this" {
  name                 = "tf-autoscaling-attachment-demo"
  launch_configuration = aws_launch_configuration.this.name
  vpc_zone_identifier  = [aws_subnet.a.id, aws_subnet.b.id]
  min_size             = 2
  max_size             = 2
  health_check_type    = "ELB"
}

resource "aws_autoscaling_attachment" "this" {
  autoscaling_group_name = aws_autoscaling_group.this.name
  lb_target_group_arn    = aws_lb_target_group.green.arn
}

data "aws_autoscaling_group" "this" {
  name = aws_autoscaling_group.this.name

  depends_on = [aws_autoscaling_attachment.this]

  lifecycle {
    postcondition {
      condition     = toset(self.target_group_arns) == toset([aws_lb_target_group.green.arn])
      error_message = "unexpected target groups: ${jsonencode(self.target_group_arns)}"
    }
  }
}
